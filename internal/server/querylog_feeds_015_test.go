package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestFeedToolbarDisabledUntilSourcesExist(t *testing.T) {
	feeds := `{"lists":[],"loaded":[],"rules":0}`
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/blocklists" {
			fmt.Fprint(w, feeds)
			return
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	session := s.auth.makeSession()
	empty := gapRequest(t, s, session, "GET", "/blocklists", nil)
	if empty.Code != 200 || !strings.Contains(empty.Body.String(), `class="feed-actions"`) ||
		!strings.Contains(empty.Body.String(), `disabled title="No sources configured"`) {
		t.Fatalf("empty feeds toolbar wrong: HTTP %d", empty.Code)
	}
	feeds = `{"lists":[{"id":"ads","name":"ADS","enabled":true,"api_managed":true,"url":"https://feeds.example/list.txt"}],"loaded":[],"rules":1}`
	active := gapRequest(t, s, session, "GET", "/blocklists", nil)
	if active.Code != 200 || strings.Contains(active.Body.String(), `disabled title="No sources configured"`) ||
		!strings.Contains(active.Body.String(), `data-source-toggle`) ||
		!strings.Contains(active.Body.String(), `/blocklists/sources/ads/disable`) {
		t.Fatalf("active feeds toolbar wrong: HTTP %d", active.Code)
	}
}

func TestSourceStatusUncheckedDisablesOnSave(t *testing.T) {
	var saved map[string]any
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/blocklists/ads":
			fmt.Fprint(w, `{"source":{"id":"ads","name":"ADS","enabled":true,"format":"auto"},"api_managed":true}`)
		case r.Method == "PATCH" && r.URL.Path == "/api/v1/blocklists/ads":
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `{"id":"ads"}`)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	}))
	session := s.auth.makeSession()
	formPage := gapRequest(t, s, session, "GET", "/blocklists/sources/ads/edit", nil)
	if formPage.Code != 200 || !strings.Contains(formPage.Body.String(), `type="checkbox" name="enabled" id="source-enabled"`) {
		t.Fatalf("source status is not a checkbox: %d", formPage.Code)
	}
	savedPage := gapRequest(t, s, session, "POST", "/blocklists/sources/ads/edit", url.Values{"name": {"ADS"}, "format": {"auto"}})
	if savedPage.Code != 303 || saved["enabled"] != false {
		t.Fatalf("unchecked source wasn't disabled: HTTP %d payload=%#v", savedPage.Code, saved)
	}
}

func TestQueryLogSamplingAndCategoryConfiguration(t *testing.T) {
	var saved map[string]any
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/logging":
			fmt.Fprint(w, `{"resolver_query":{"enabled":true,"path":"resolver-query.log","format":"jsonl","include":{"allowed":false,"cached":false,"blocked":true,"errors":true},"sample_every":1,"anonymize_clients":true,"queue_capacity":8192,"batch_size":256,"flush_interval":"1s"},"resolver_status":{"enabled":true,"active":true,"queue":{"dropped_total":0}},"zone_query":{"enabled":false},"zone_status":{"enabled":false}}`)
		case r.Method == "PUT" && r.URL.Path == "/api/v1/logging/resolver-query":
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `{"resolver_query":{}}`)
		case r.Method == "GET" && r.URL.Path == "/api/v1/logging/resolver-query":
			fmt.Fprint(w, `{"items":[],"has_more":false}`)
		default:
			t.Errorf("unexpected API request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	session := s.auth.makeSession()
	formPage := gapRequest(t, s, session, "GET", "/query-log", nil)
	if formPage.Code != 200 || !strings.Contains(formPage.Body.String(), `name="sample_every"`) {
		t.Fatalf("sampling UI missing: HTTP %d", formPage.Code)
	}
	posted := gapRequest(t, s, session, "POST", "/query-log/resolver-query/configure", url.Values{
		"path": {"resolver-query.log"}, "format": {"jsonl"}, "anonymize_clients": {"true"}, "sample_every": {"100"}, "include_allowed": {"true"}, "include_blocked": {"true"}, "include_errors": {"true"},
	})
	if posted.Code != 303 || saved["sample_every"] != float64(100) {
		t.Fatalf("sampling not saved HTTP %d body %#v", posted.Code, saved)
	}
	include, ok := saved["include"].(map[string]any)
	if !ok || include["allowed"] != true || include["blocked"] != true || include["errors"] != true || include["cached"] != false {
		t.Fatalf("wrong log event category settings: %#v", saved["include"])
	}
	invalid := gapRequest(t, s, session, "POST", "/query-log/resolver-query/configure", url.Values{"path": {"resolver-query.log"}, "format": {"jsonl"}, "anonymize_clients": {"true"}, "sample_every": {"0"}})
	if invalid.Code != 400 {
		t.Fatalf("invalid sampling accepted: %d", invalid.Code)
	}
}
