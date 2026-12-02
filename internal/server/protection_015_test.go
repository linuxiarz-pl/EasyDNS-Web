package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestRelease020BlocklistSourceCRUDAndConfirmation(t *testing.T) {
	writes := make([]struct {
		method, path string
		data         map[string]any
	}, 0)
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/blocklists/ads":
			fmt.Fprint(w, `{"source":{"id":"ads","name":"My ads","url":"https://feeds.example/ads.txt?REDACTED","enabled":true,"format":"auto"},"api_managed":true}`)
		default:
			body := map[string]any{}
			if r.Method == "POST" || r.Method == "PATCH" {
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
			}
			if r.Method != "GET" {
				writes = append(writes, struct {
					method, path string
					data         map[string]any
				}{r.Method, r.URL.Path, body})
			}
			fmt.Fprint(w, `{"id":"ads"}`)
		}
	}))
	sess := s.auth.makeSession()
	created := gapRequest(t, s, sess, "POST", "/blocklists/sources", url.Values{"id": {"ads"}, "name": {"Ads source"}, "url": {"https://feeds.example/ads.txt?access=SECRET"}, "format": {"auto"}, "enabled": {"true"}})
	if created.Code != 303 || len(writes) != 1 || writes[0].path != "/api/v1/blocklists" || writes[0].data["id"] != "ads" {
		t.Fatalf("create=%d writes=%#v", created.Code, writes)
	}
	got := gapRequest(t, s, sess, "GET", "/blocklists/sources/ads/edit", nil)
	if got.Code != 200 || strings.Contains(got.Body.String(), "?REDACTED") || strings.Contains(got.Body.String(), "SECRET") {
		t.Fatalf("source URL secret disclosed: %d", got.Code)
	}
	edited := gapRequest(t, s, sess, "POST", "/blocklists/sources/ads/edit", url.Values{"name": {"New display name"}, "format": {"auto"}, "enabled": {"true"}})
	if edited.Code != 303 || writes[1].method != "PATCH" || writes[1].path != "/api/v1/blocklists/ads" {
		t.Fatalf("edit=%d writes=%#v", edited.Code, writes)
	}
	if _, ok := writes[1].data["url"]; ok {
		t.Fatalf("editing display name must not override secret URL: %#v", writes[1].data)
	}
	confirm := gapRequest(t, s, sess, "GET", "/blocklists/sources/ads/delete", nil)
	if confirm.Code != 200 || !strings.Contains(confirm.Body.String(), "Exact identifier") {
		t.Fatalf("confirm UI missing %d", confirm.Code)
	}
	count := len(writes)
	denied := gapRequest(t, s, sess, "POST", "/blocklists/sources/ads/delete", url.Values{"confirm": {"wrong"}})
	if denied.Code == 303 || len(writes) != count {
		t.Fatal("wrong confirmation deleted blocklist")
	}
	deleted := gapRequest(t, s, sess, "POST", "/blocklists/sources/ads/delete", url.Values{"confirm": {"ads"}})
	if deleted.Code != 303 || writes[len(writes)-1].method != "DELETE" {
		t.Fatalf("delete=%d writes=%#v", deleted.Code, writes)
	}
}

func TestRelease020QueryLogPrivacyFilteringAndProtection(t *testing.T) {
	calls := make([]string, 0)
	var put map[string]any
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/logging":
			fmt.Fprint(w, `{"resolver_query":{"enabled":false,"path":"/var/log/easydns/resolver-query.log","format":"jsonl","anonymize_clients":true,"sample_every":1,"include":{"allowed":false,"blocked":true,"cached":false,"errors":true},"queue_capacity":8192,"batch_size":256,"flush_interval":"1s"},"resolver_status":{"enabled":false,"active":false,"written_total":1,"write_errors_total":0,"queue":{"dropped_total":0}},"zone_query":{"enabled":false,"path":"zone-query.log"},"zone_status":{"enabled":false,"active":false}}`)
		case r.Method == "GET" && r.URL.Path == "/api/v1/logging/resolver-query":
			if r.URL.Query().Get("qname") != "example" {
				t.Errorf("qname filter missing: %s", r.URL)
			}
			fmt.Fprint(w, `{"items":[{"timestamp":"2026-01-01T00:00:00Z","client":"192.0.2.0/24","qname":"<script>example</script>","qtype":"A","rcode":"NXDOMAIN","decision":"blocked","source":"blocked","latency_us":23}],"next_cursor":"1:2@55","has_more":true}`)
		case r.Method == "PUT" && r.URL.Path == "/api/v1/logging/resolver-query":
			if err := json.NewDecoder(r.Body).Decode(&put); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `{"resolver_query":{}}`)
		case r.Method == "POST" && r.URL.Path == "/api/v1/logging/resolver-query/enable":
			fmt.Fprint(w, `{"resolver_query":{"enabled":true}}`)
		case r.Method == "POST" && r.URL.Path == "/api/v1/policies/disable":
			fmt.Fprint(w, `{"enabled":false}`)
		default:
			t.Errorf("unexpected native operation %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"message":"unknown route"}}`)
		}
	}))
	sess := s.auth.makeSession()
	got := gapRequest(t, s, sess, "GET", "/query-log?qname=example", nil)
	if got.Code != 200 || !strings.Contains(got.Body.String(), "192.0.2.0/24") || strings.Contains(got.Body.String(), "<script>example</script>") || !strings.Contains(got.Body.String(), "Older entries") {
		t.Fatalf("query log view broken/unsafe %d %s", got.Code, got.Body.String())
	}
	on := gapRequest(t, s, sess, "POST", "/query-log/resolver-query/enable", url.Values{})
	if on.Code != 303 {
		t.Fatalf("enable %d", on.Code)
	}
	cfg := gapRequest(t, s, sess, "POST", "/query-log/resolver-query/configure", url.Values{"path": {"/var/log/easydns/resolver-query.log"}, "format": {"text"}, "anonymize_clients": {"true"}, "sample_every": {"1"}})
	if cfg.Code != 303 || put["format"] != "text" || put["anonymize_clients"] != true || put["queue_capacity"] != float64(8192) {
		t.Fatalf("query config corrupted %d %#v", cfg.Code, put)
	}
	policy := gapRequest(t, s, sess, "POST", "/policies/protection", url.Values{"enabled": {"false"}})
	if policy.Code != 303 {
		t.Fatalf("protection switch=%d", policy.Code)
	}
	if !strings.Contains(strings.Join(calls, "\n"), "POST /api/v1/policies/disable") {
		t.Fatalf("protection switch did not use API: %#v", calls)
	}
}
