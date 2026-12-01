package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func gapRequest(t *testing.T, s *Server, sess, method, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		form.Set("_csrf", s.auth.csrf(strings.Join(strings.Split(sess, ".")[:2], ".")))
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, "http://example.test"+path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestAPIGapCreateSecondaryAndZoneExport(t *testing.T) {
	var created map[string]any
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/zones" && r.Method == "POST":
			if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
				t.Error(err)
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"name":"copy.test.","kind":"secondary"}`)
		case r.URL.Path == "/api/v1/zones/copy.test./file":
			fmt.Fprint(w, `{"zone_file":"$ORIGIN copy.test.\n@ 60 IN NS ns.copy.test.\n","serial":1}`)
		case r.URL.Path == "/api/v1/zones/example.test./file":
			fmt.Fprint(w, `{"zone_file":"$ORIGIN example.test.\n@ 60 IN NS ns.example.test.\n","serial":1}`)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":{"message":"not found"}}`)
		}
	}))
	sess := s.auth.makeSession()
	if w := gapRequest(t, s, sess, "GET", "/zones/secondary", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "Primary servers") {
		t.Fatalf("secondary form=%d %s", w.Code, w.Body.String())
	}
	form := url.Values{"name": {"copy.test"}, "mode": {"secondary"}, "primaries": {"192.0.2.5:53\n192.0.2.6:53"}, "allow_notify": {"192.0.2.0/24"}}
	if w := gapRequest(t, s, sess, "POST", "/zones", form); w.Code != 303 {
		t.Fatalf("create secondary=%d %s", w.Code, w.Body.String())
	}
	if created["kind"] != "secondary" || len(created["primaries"].([]any)) != 2 {
		t.Fatalf("wrong payload %#v", created)
	}
	w := gapRequest(t, s, sess, "GET", "/zones/example.test./export", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "$ORIGIN example.test.") || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("export=%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "generated-admin-token") {
		t.Fatal("bearer token leaked to export")
	}
}

func TestAPIGapMutationsAndOwnership(t *testing.T) {
	type call struct {
		method, path string
		body         map[string]any
	}
	calls := []call{}
	id := "0123456789abcdef"
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/upstreams" && r.Method == "GET":
			fmt.Fprintf(w, `{"items":[{"group":"default","servers":[{"id":"%s","address":"192.0.2.1:53","editable":true}]}]}`, id)
		case r.URL.Path == "/api/v1/blocklists/rules" && r.Method == "GET":
			fmt.Fprintf(w, `{"items":[{"id":"%s","rule":"bad.example"}]}`, id)
		case r.URL.Path == "/api/v1/policies" && r.Method == "GET":
			fmt.Fprint(w, `{"acls":{"internal":["192.0.2.0/24"]},"api_managed_acls":["internal"],"views":[{"name":"office","clients":["192.0.2.0/24"]}],"api_managed_views":["office"],"rate_limit":{"enabled":true,"per_client_qps":100},"rate_limit_overridden":true}`)
		default:
			data := map[string]any{}
			if r.Method == "PUT" || r.Method == "POST" {
				if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
					t.Error(err)
				}
			}
			calls = append(calls, call{r.Method, r.URL.Path, data})
			fmt.Fprint(w, `{"updated":true}`)
		}
	}))
	sess := s.auth.makeSession()
	cases := []struct {
		path           string
		form           url.Values
		method, target string
	}{
		{"/upstreams/" + id + "/edit", url.Values{"address": {"tls://192.0.2.10#example.test"}}, "PUT", "/api/v1/upstreams/" + id},
		{"/blocklists/rules/" + id + "/edit", url.Values{"rule": {"newbad.example"}}, "PUT", "/api/v1/blocklists/rules/" + id},
		{"/acl", url.Values{"name": {"trusted"}, "clients": {"192.0.2.0/24"}}, "PUT", "/api/v1/policies/acls/trusted"},
		{"/views", url.Values{"name": {"newview"}, "clients": {"192.0.2.0/24"}, "resolution": {"refuse"}, "recursion": {"inherit"}, "forward_zones": {""}}, "PUT", "/api/v1/policies/views/newview"},
		{"/rate-limiting", url.Values{"json": {`{"enabled":true,"per_client_qps":100}`}}, "PUT", "/api/v1/policies/rate-limit"},
	}
	for _, tc := range cases {
		w := gapRequest(t, s, sess, "POST", tc.path, tc.form)
		if w.Code != 303 {
			t.Fatalf("POST %s =%d %s", tc.path, w.Code, w.Body.String())
		}
		got := calls[len(calls)-1]
		if got.path != tc.target || got.method != tc.method {
			t.Fatalf("unexpected backend call %#v want %s %s", got, tc.method, tc.target)
		}
		if tc.path == "/views" {
			if a, ok := got.body["forward_zones"].([]any); !ok || len(a) != 0 {
				t.Fatalf("empty forward zones must be [], got %#v", got.body)
			}
		}
	}
	// A destructive action requires typed confirmation, even with valid CSRF.
	count := len(calls)
	if w := gapRequest(t, s, sess, "POST", "/upstreams/"+id+"/delete", url.Values{"confirm": {"wrong"}}); w.Code != 200 {
		t.Fatalf("delete denied status=%d", w.Code)
	}
	if len(calls) != count {
		t.Fatal("delete issued without correct confirmation")
	}
	if w := gapRequest(t, s, sess, "POST", "/upstreams/"+id+"/delete", url.Values{"confirm": {"192.0.2.1:53"}}); w.Code != 303 {
		t.Fatalf("confirmed delete=%d %s", w.Code, w.Body.String())
	}
	if len(calls) != count+1 || calls[len(calls)-1].method != "DELETE" {
		t.Fatal("confirmed delete not forwarded")
	}
	// Authentication without CSRF must not reach the API.
	r := httptest.NewRequest("POST", "http://example.test/acl", strings.NewReader("name=forged"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 403 || len(calls) != count+1 {
		t.Fatal("CSRF guard failed")
	}
}

func TestAPIGapRejectFileOwnedZoneSettings(t *testing.T) {
	writes := 0
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			writes++
			t.Error("unexpected backend mutation")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `"1"`)
		fmt.Fprint(w, `{"name":"file.test.","kind":"primary","loaded":true,"api_managed":false,"config":{"transfer_acl":[]}}`)
	}))
	sess := s.auth.makeSession()
	w := gapRequest(t, s, sess, "GET", "/zones/file.test./settings", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Configuration-file owned") {
		t.Fatalf("ownership message missing: %d %s", w.Code, w.Body.String())
	}
	w = gapRequest(t, s, sess, "POST", "/zones/file.test./settings", url.Values{"transfer_acl": {"0.0.0.0/0"}})
	if w.Code != 200 || writes != 0 {
		t.Fatalf("config-owned zone edited: %d writes=%d %s", w.Code, writes, w.Body.String())
	}
}
