package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Model the 0.1.9 wire contract, not the removed /logging/query or PUT /logging routes.
// This also verifies that the page never forwards browser-supplied paths to EasyDNS.
func TestQueryLogStreamsAndCursorIsolation(t *testing.T) {
	type mutation struct {
		method, path string
		data         map[string]any
	}
	mutations := []mutation{}
	var tails []string
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if got := r.Header.Get("Authorization"); got != "Bearer generated-admin-token" {
			t.Errorf("unexpected native API bearer credential %q", got)
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/logging":
			fmt.Fprint(w, `{
			 "resolver_query":{"enabled":true,"path":"resolver-query.log","format":"jsonl","anonymize_clients":true,"include":{"allowed":false,"blocked":true,"cached":false,"errors":true},"sample_every":1,"queue_capacity":1024,"batch_size":32,"flush_interval":"2s"},
			 "resolver_status":{"enabled":true,"active":true,"written_total":99,"write_errors_total":0,"queue":{"capacity":1024,"pending":2,"dropped_total":0}},
			 "zone_query":{"enabled":false,"path":"zone-query.log","format":"jsonl","anonymize_clients":true,"include":{"allowed":true,"blocked":false,"cached":true,"errors":true},"sample_every":3,"queue_capacity":512,"batch_size":16,"flush_interval":"500ms"},
			 "zone_status":{"enabled":false,"active":false,"path":"/var/log/easydns/zone-query.log","written_total":14,"sampled_out_total":4,"write_errors_total":1,"queue":{"capacity":512,"pending":0,"dropped_total":2}}
			}`)
		case r.Method == "GET" && (r.URL.Path == "/api/v1/logging/resolver-query" || r.URL.Path == "/api/v1/logging/zone-query"):
			tails = append(tails, r.URL.String())
			if r.URL.Path == "/api/v1/logging/zone-query" {
				if cursor := r.URL.Query().Get("cursor"); cursor != "" && cursor != "f:9@42" {
					t.Errorf("unexpected native cursor %q", cursor)
				}
				if r.URL.Query().Get("qname") != "exa&mple" || r.URL.Query().Get("source") != "authoritative" || r.URL.Query().Get("limit") != "50" {
					t.Errorf("zone history filters lost: %s", r.URL)
				}
				fmt.Fprint(w, `{"items":[{"timestamp":"2026-12-02T10:00:00Z","client":"192.0.2.0/24","qname":"<script>attack</script>","qtype":"A","rcode":"NOERROR","decision":"allowed","source":"authoritative","cached":true,"latency_us":7}],"next_cursor":"f:9@42","has_more":true,"rotated":true,"generation":"f:9"}`)
			} else {
				fmt.Fprint(w, `{"items":[{"text":"<img src=x onerror=alert(1)>"}],"has_more":false}`)
			}
		case r.Method == "POST" && (strings.HasPrefix(r.URL.Path, "/api/v1/logging/resolver-query/") || strings.HasPrefix(r.URL.Path, "/api/v1/logging/zone-query/")):
			mutations = append(mutations, mutation{method: r.Method, path: r.URL.Path})
			fmt.Fprint(w, `{"ok":true}`)
		case r.Method == "PUT" && r.URL.Path == "/api/v1/logging/zone-query":
			data := map[string]any{}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				t.Fatal(err)
			}
			mutations = append(mutations, mutation{method: r.Method, path: r.URL.Path, data: data})
			fmt.Fprint(w, `{"zone_query":{},"zone_status":{}}`)
		default:
			t.Errorf("unexpected logging API endpoint: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"message":"unknown route"}}`)
		}
	}))
	sess := s.auth.makeSession()
	zone := gapRequest(t, s, sess, "GET", "/query-log?stream=zone-query&qname=exa%26mple&source=authoritative", nil)
	if zone.Code != http.StatusOK {
		t.Fatalf("zone page HTTP %d: %s", zone.Code, zone.Body.String())
	}
	body := zone.Body.String()
	for _, want := range []string{
		"Authoritative query history", "Resolver queries", "14", "SAMPLED OUT", "DROPPED EVENTS",
		"Log rotated", "Older entries", "source=authoritative", "stream=zone-query", "f%3A9%4042", "name=\"source\"", "CACHED",
		`action="/query-log/zone-query/configure"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("zone page missing %q", want)
		}
	}
	for _, secret := range []string{"generated-admin-token", "<script>attack</script>"} {
		if strings.Contains(body, secret) {
			t.Errorf("zone history leaked %q", secret)
		}
	}
	if !strings.Contains(body, "&lt;script&gt;attack&lt;/script&gt;") {
		t.Error("query name not HTML-escaped")
	}
	older := gapRequest(t, s, sess, "GET", "/query-log?stream=zone-query&cursor=f%3A9%4042&qname=exa%26mple&source=authoritative", nil)
	if older.Code != http.StatusOK || !strings.Contains(older.Body.String(), "Authoritative query history") {
		t.Fatalf("older log page failed: %d", older.Code)
	}
	resolver := gapRequest(t, s, sess, "GET", "/query-log?stream=resolver-query", nil)
	if resolver.Code != 200 || !strings.Contains(resolver.Body.String(), "Resolver query history") || strings.Contains(resolver.Body.String(), `<img src=x onerror=alert(1)>`) || !strings.Contains(resolver.Body.String(), "&lt;img") {
		t.Fatalf("text history not safely rendered: %d %s", resolver.Code, resolver.Body.String())
	}
	for _, action := range []string{"enable", "disable", "reopen"} {
		response := gapRequest(t, s, sess, "POST", "/query-log/zone-query/"+action, url.Values{})
		if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/query-log?stream=zone-query&notice=query-log-updated" {
			t.Fatalf("zone %s HTTP %d redirect %q", action, response.Code, response.Header().Get("Location"))
		}
	}
	cfg := gapRequest(t, s, sess, "POST", "/query-log/zone-query/configure", url.Values{
		"path": {"/var/log/easydns/zone-query.log"}, "format": {"text"}, "anonymize_clients": {"false"}, "sample_every": {"10"},
		"include_allowed": {"true"}, "include_cached": {"true"},
	})
	if cfg.Code != http.StatusSeeOther {
		t.Fatalf("zone configuration HTTP %d: %s", cfg.Code, cfg.Body.String())
	}
	if len(mutations) != 4 {
		t.Fatalf("wrong mutation count: %#v", mutations)
	}
	for i, action := range []string{"enable", "disable", "reopen"} {
		if mutations[i].path != "/api/v1/logging/zone-query/"+action || mutations[i].method != "POST" {
			t.Errorf("wrong zone action: %#v", mutations[i])
		}
	}
	saved := mutations[3]
	if saved.method != "PUT" || saved.path != "/api/v1/logging/zone-query" {
		t.Fatalf("wrong configuration route: %#v", saved)
	}
	for name, want := range map[string]any{
		"enabled": false, "path": "/var/log/easydns/zone-query.log", "format": "text", "anonymize_clients": false,
		"sample_every": float64(10), "queue_capacity": float64(512), "batch_size": float64(16), "flush_interval": "500ms",
	} {
		if saved.data[name] != want {
			t.Errorf("zone config %q: got %#v want %#v", name, saved.data[name], want)
		}
	}
	include := saved.data["include"].(map[string]any)
	for name, want := range map[string]bool{"allowed": true, "cached": true, "blocked": false, "errors": false} {
		if include[name] != want {
			t.Errorf("zone config include %q: got %#v want %#v", name, include[name], want)
		}
	}
	if len(tails) != 3 || !strings.HasPrefix(tails[0], "/api/v1/logging/zone-query?") || !strings.Contains(tails[1], "cursor=f%3A9%4042") || !strings.HasPrefix(tails[2], "/api/v1/logging/resolver-query?") {
		t.Fatalf("stream routing failed: %#v", tails)
	}
}

func TestQueryLogAdminHistoryPrivilegeAndIdleStatus(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/logging":
			fmt.Fprint(w, `{"resolver_query":{"enabled":true,"path":"resolver-query.log","format":"jsonl","anonymize_clients":true,"sample_every":1,"include":{"allowed":false,"blocked":false,"cached":false,"errors":false}},"resolver_status":{"enabled":true,"active":false,"workers":0,"queue":{"dropped_total":0}},"zone_query":{"enabled":false,"path":"zone-query.log"},"zone_status":{"enabled":false,"active":false}}`)
		case "/api/v1/logging/resolver-query":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"status":403,"message":"query log requires administrator role"}}`)
		default:
			t.Errorf("unexpected API endpoint %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	page := gapRequest(t, s, s.auth.makeSession(), "GET", "/query-log", nil)
	if page.Code != 200 {
		t.Fatalf("page failed HTTP %d", page.Code)
	}
	for _, want := range []string{"requires an EasyDNS admin token", "Enabled", "Idle", "no event categories are selected", "Query history (requires an EasyDNS admin token): EasyDNS HTTP 403"} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestQueryLogContractAndInputValidation(t *testing.T) {
	putCount := 0
	endpointCalls := 0
	legacy := false
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		endpointCalls++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/logging" && r.Method == "GET" {
			if legacy {
				fmt.Fprint(w, `{"query":{"enabled":true},"status":{"enabled":true}}`)
			} else {
				fmt.Fprint(w, `{"resolver_query":{"enabled":false,"path":"resolver-query.log","format":"jsonl","anonymize_clients":true,"sample_every":1,"queue_capacity":8192,"batch_size":256,"flush_interval":"1s","include":{"allowed":false,"cached":false,"blocked":true,"errors":true}},"resolver_status":{"enabled":false,"active":false},"zone_query":{"enabled":false,"path":"zone-query.log","include":{"allowed":true,"cached":true,"blocked":false,"errors":true}},"zone_status":{"enabled":false,"active":false}}`)
			}
			return
		}
		if r.Method == "PUT" {
			putCount++
		}
		if r.URL.Path == "/api/v1/logging/resolver-query" || r.URL.Path == "/api/v1/logging/zone-query" {
			fmt.Fprint(w, `{"items":[],"has_more":false}`)
			return
		}
		t.Errorf("unexpected API method/route %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotFound)
	}))
	sess := s.auth.makeSession()
	for _, path := range []string{
		"/query-log?stream=../../policies", "/query-log?stream=unknown",
	} {
		if resp := gapRequest(t, s, sess, "GET", path, nil); resp.Code != http.StatusBadRequest {
			t.Errorf("invalid stream %q accepted: %d", path, resp.Code)
		}
	}
	for _, path := range []string{
		"/query-log/query/enable", "/query-log/zone-query/unknown", "/query-log/resolver-query/configure/extra",
	} {
		if resp := gapRequest(t, s, sess, "POST", path, url.Values{}); resp.Code != http.StatusNotFound {
			t.Errorf("invalid action %q accepted: %d", path, resp.Code)
		}
	}
	base := url.Values{"path": {"resolver-query.log"}, "format": {"jsonl"}, "sample_every": {"1"}, "anonymize_clients": {"true"}}
	cases := []struct{ field, value string }{{"path", ""}, {"format", "xml"}, {"sample_every", "0"}, {"sample_every", "10001"}, {"anonymize_clients", "yes"}}
	for _, tc := range cases {
		form := url.Values{}
		for k, v := range base {
			form[k] = append([]string(nil), v...)
		}
		form.Set(tc.field, tc.value)
		resp := gapRequest(t, s, sess, "POST", "/query-log/resolver-query/configure", form)
		if resp.Code != http.StatusBadRequest {
			t.Errorf("invalid %s=%q accepted: %d", tc.field, tc.value, resp.Code)
		}
	}
	if putCount != 0 {
		t.Fatalf("invalid forms made %d native writes", putCount)
	}
	noCsrf := gapRequest(t, s, sess, "POST", "/query-log/resolver-query/enable", nil)
	if noCsrf.Code != http.StatusForbidden {
		t.Errorf("CSRF bypass: %d", noCsrf.Code)
	}
	beforeLegacy := endpointCalls
	legacy = true
	old := gapRequest(t, s, sess, "GET", "/query-log", nil)
	if old.Code != 200 || !strings.Contains(old.Body.String(), "does not expose the 0.1.9") || endpointCalls != beforeLegacy+1 {
		t.Fatalf("removed logging API not detected: %d calls %d %s", old.Code, endpointCalls-beforeLegacy, old.Body.String())
	}
}
