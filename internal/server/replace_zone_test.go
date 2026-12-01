package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestReplaceZoneFullEditSendsFileAndETag(t *testing.T) {
	zone := "$ORIGIN example.test.\n@ 60 IN SOA ns.example.test. hostmaster.example.test. 9 3600 900 1209600 60\nwww 60 IN A 192.0.2.10\n"
	edited := strings.Replace(zone, "192.0.2.10", "192.0.2.20", 1)
	writes := 0
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/zones/example.test.":
			w.Header().Set("ETag", `"9"`)
			fmt.Fprint(w, `{"name":"example.test.","kind":"primary","serial":9,"loaded":true}`)
		case r.Method == "GET" && r.URL.Path == "/api/v1/zones/example.test./file":
			w.Header().Set("ETag", `"9"`)
			_ = json.NewEncoder(w).Encode(map[string]any{"zone_file": zone, "serial": 9})
		case r.Method == "PUT" && r.URL.Path == "/api/v1/zones/example.test.":
			writes++
			if r.Header.Get("If-Match") != `"9"` {
				t.Errorf("missing current ETag: %q", r.Header.Get("If-Match"))
			}
			var body struct {
				ZoneFile string `json:"zone_file"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.ZoneFile != edited {
				t.Errorf("zone text was modified or truncated: %q", body.ZoneFile)
			}
			fmt.Fprint(w, `{"serial":10,"removed":1,"added":1,"unchanged":false}`)
		default:
			t.Errorf("unexpected native request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	sess := s.auth.makeSession()
	page := gapRequest(t, s, sess, "GET", "/zones/example.test./replace", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "192.0.2.10") || !strings.Contains(page.Body.String(), `name="etag" value="&#34;9&#34;"`) {
		t.Fatalf("prefill did not include current snapshot/ETag: %d %s", page.Code, page.Body.String())
	}
	posted := gapRequest(t, s, sess, "POST", "/zones/example.test./replace", url.Values{
		"zone_file": {edited}, "etag": {`"9"`}, "confirm": {"REPLACE"},
	})
	if writes != 1 || posted.Code != http.StatusSeeOther || posted.Header().Get("Location") != "/zones/example.test.?notice=zone-replaced" {
		t.Fatalf("replacement not acknowledged: writes=%d status=%d redirect=%q body=%s", writes, posted.Code, posted.Header().Get("Location"), posted.Body.String())
	}
}

func TestReplaceZoneErrorsKeepManualEditsVisible(t *testing.T) {
	zone := "$ORIGIN example.test.\nwww IN TXT \"very important <not saved>\"\n"
	status := http.StatusPreconditionFailed
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "PUT" {
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"error":{"status":%d,"message":"zone changed or invalid"}}`, status)
		}
	}))
	sess := s.auth.makeSession()
	form := url.Values{"zone_file": {zone}, "etag": {`"2"`}, "confirm": {"REPLACE"}}
	for _, code := range []int{http.StatusPreconditionFailed, http.StatusUnprocessableEntity} {
		status = code
		page := gapRequest(t, s, sess, "POST", "/zones/example.test./replace", form)
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "very important &lt;not saved&gt;") || !strings.Contains(page.Body.String(), "zone changed or invalid") {
			t.Fatalf("HTTP %d lost operator edits or error: %d %s", code, page.Code, page.Body.String())
		}
		if code == http.StatusPreconditionFailed && !strings.Contains(page.Body.String(), "copy it, reload the current snapshot") {
			t.Fatal("stale ETag must instruct operator how to retain edits safely")
		}
	}
}

func TestReplaceZoneNoopIsNotReportedAsSaved(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"serial":11,"unchanged":true}`)
		}
	}))
	sess := s.auth.makeSession()
	posted := gapRequest(t, s, sess, "POST", "/zones/example.test./replace", url.Values{
		"zone_file": {"$ORIGIN example.test."}, "etag": {`"11"`}, "confirm": {"REPLACE"},
	})
	if posted.Code != http.StatusSeeOther || !strings.Contains(posted.Header().Get("Location"), "notice=zone-unchanged") {
		t.Fatalf("no-op was presented as saved: %d %s", posted.Code, posted.Header().Get("Location"))
	}
}
