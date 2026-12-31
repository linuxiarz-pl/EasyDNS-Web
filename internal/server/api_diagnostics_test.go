package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestContractAndPreflightForSelectedServer(t *testing.T) {
	calls := map[string]int{}
	panel := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/openapi.json":
			fmt.Fprint(w, `{"info":{"version":"0.1.6"},"paths":{"/api/v1/status":{"get":{}},"/api/v1/zones":{"post":{}},"/api/v1/zones/{zone}/settings":{"put":{}},"/api/v1/config/check":{"get":{}}}}`)
		case "/api/v1/logging":
			fmt.Fprint(w, `{"resolver_query":{"enabled":false},"resolver_status":{"enabled":false,"active":false},"zone_query":{"enabled":false},"zone_status":{"enabled":false,"active":false}}`)
		case "/api/v1/config/check":
			fmt.Fprint(w, `{"valid":false,"errors":1,"warnings":1,"issues":[{"severity":"error","path":"zones[0].name","message":"invalid zone name"},{"severity":"warning","path":"recursion.allowed_clients","message":"broad client network"}]}`)
		default:
			t.Errorf("unexpected native endpoint %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	w := gapRequest(t, panel, panel.auth.makeSession(), http.MethodGet, "/configuration/diagnostics", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("diagnostics status %d: %s", w.Code, w.Body.String())
	}
	for _, want := range []string{"API contract coverage", "0.1.6", "4 / 49", "Missing", "zones[0].name", "invalid zone name", "broad client network", "Configuration preflight", "Query logging API (runtime)", "Both streams detected"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("diagnostics did not show %q", want)
		}
	}
	if calls["/api/v1/config/check"] != 1 || calls["/api/v1/openapi.json"] != 1 || calls["/api/v1/logging"] != 1 || len(calls) != 3 {
		t.Fatalf("diagnostics should call two read-only endpoints once: %v", calls)
	}
	if strings.Contains(w.Body.String(), "generated-admin-token") {
		t.Fatal("API credential leaked in diagnostics")
	}
}

func TestConfigPreflightMissingOnOldServerIsNotMisrepresentedAsSuccess(t *testing.T) {
	panel := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":{"status":404,"message":"not found"}}`)
	}))
	w := gapRequest(t, panel, panel.auth.makeSession(), http.MethodGet, "/configuration/diagnostics", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "preflight unavailable") {
		t.Fatalf("absent native API must be handled clearly: %d %s", w.Code, w.Body.String())
	}
}

func TestSecondarySettingsRoundTripAndOptimisticConcurrency(t *testing.T) {
	writes := 0
	saved := map[string]any{}
	panel := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/zones/copy.test.":
			fmt.Fprint(w, `{"name":"copy.test.","kind":"secondary","api_managed":true,"settings_etag":"\"cfg-original\"","config":{"transfer_acl":[],"primaries":["192.0.2.1:53"],"allow_notify":[],"views":[],"transfer":{"prefer":"ixfr","fallback_axfr":true,"tsig_key":"outgoing-key","timeout":"120s","max_records":2000000}}}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/zones/copy.test./settings":
			writes++
			if got := r.Header.Get("If-Match"); got != `"cfg-original"` {
				t.Errorf("expected config ETag, got %q", got)
			}
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
			if writes == 1 {
				w.WriteHeader(http.StatusPreconditionFailed)
				fmt.Fprint(w, `{"error":{"status":412,"message":"zone settings changed"}}`)
			} else {
				fmt.Fprint(w, `{"updated":true}`)
			}
		default:
			t.Errorf("unexpected backend %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	sess := panel.auth.makeSession()
	w := gapRequest(t, panel, sess, http.MethodGet, "/zones/copy.test./settings", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Outgoing AXFR/IXFR settings") || !strings.Contains(w.Body.String(), "outgoing-key") {
		t.Fatalf("settings form not populated: %d %s", w.Code, w.Body.String())
	}
	form := url.Values{
		"settings_etag": {`"cfg-original"`},
		"primaries":     {"192.0.2.1:53"}, "allow_notify": {"192.0.2.0/24"},
		"transfer_prefer": {"axfr"}, "transfer_timeout": {"30s"},
		"transfer_max_records": {"1000"}, "transfer_fallback_axfr": {"on"},
		"transfer_client_tsig_key": {"updated-outgoing-key"},
	}
	w = gapRequest(t, panel, sess, http.MethodPost, "/zones/copy.test./settings", form)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "modified elsewhere") {
		t.Fatalf("stale config needs conflict guidance: %d %s", w.Code, w.Body.String())
	}
	if _, exists := saved["transfer_tsig_key"]; exists {
		t.Fatal("Secondary must not use inbound transfer_tsig_key")
	}
	transfer, ok := saved["transfer"].(map[string]any)
	if !ok || transfer["tsig_key"] != "updated-outgoing-key" || transfer["prefer"] != "axfr" || transfer["timeout"] != "30s" || transfer["max_records"] != float64(1000) || transfer["fallback_axfr"] != true {
		t.Fatalf("incorrect outgoing client transfer settings: %#v", transfer)
	}
	w = gapRequest(t, panel, sess, http.MethodPost, "/zones/copy.test./settings", form)
	if w.Code != http.StatusSeeOther || writes != 2 {
		t.Fatalf("successful retry should redirect: %d %s", w.Code, w.Body.String())
	}
}

func TestPrimarySettingsBoundedAndAuthenticatedUpdates(t *testing.T) {
	writes := 0
	var saved map[string]any
	panel := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			fmt.Fprint(w, `{"name":"primary.test.","kind":"primary","api_managed":true,"settings_etag":"\"cfg-one\"","config":{"journal_size":100,"update_keys":[],"update_acl":[],"views":[],"transfer_acl":[],"notify":[]}}`)
		case http.MethodPut:
			writes++
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
		}
	}))
	sess := panel.auth.makeSession()
	invalid := url.Values{"settings_etag": {`"cfg-one"`}, "journal_size": {"100"}, "update_acl": {"192.0.2.0/24"}}
	w := gapRequest(t, panel, sess, http.MethodPost, "/zones/primary.test./settings", invalid)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Unsigned DNS updates cannot be enabled") || writes != 0 {
		t.Fatalf("unsigned DDNS restrictions bypassed: code=%d writes=%d", w.Code, writes)
	}
	valid := url.Values{"settings_etag": {`"cfg-one"`}, "journal_size": {"512"}, "update_keys": {"ddns-key"}, "update_acl": {"192.0.2.0/24"}, "transfer_tsig_key": {"transfer-in-key"}}
	w = gapRequest(t, panel, sess, http.MethodPost, "/zones/primary.test./settings", valid)
	if w.Code != http.StatusSeeOther || writes != 1 || saved["journal_size"] != float64(512) || saved["transfer_tsig_key"] != "transfer-in-key" {
		t.Fatalf("valid update rejected or malformed: code=%d writes=%d body=%#v", w.Code, writes, saved)
	}
	if _, exists := saved["transfer"]; exists {
		t.Fatal("Primary must not receive Secondary outbound transfer client settings")
	}
	if keys, ok := saved["update_keys"].([]any); !ok || len(keys) != 1 || keys[0] != "ddns-key" {
		t.Fatalf("update TSIG keys not saved: %#v", saved["update_keys"])
	}
}
