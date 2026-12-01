// Regression test: copy into EasyDNS-Web/internal/server/ and run:
// go test ./internal/server -run '^TestAuditRecordConflictMustPreserveText$' -count=1
// Regression for the former 412 conflict loss of unsaved form data (fixed in 0.1.4).
package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestAuditRecordConflictMustPreserveText(t *testing.T) {
	const unsaved = "AUDIT_UNSAVED_RECORD_VALUE"
	sentPUT := false
	panel := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/records/111"):
			sentPUT = true
			if got := r.Header.Get("If-Match"); got != `"9"` {
				t.Errorf("wrong If-Match: %q", got)
			}
			w.WriteHeader(http.StatusPreconditionFailed)
			fmt.Fprint(w, `{"error":{"status":412,"message":"zone serial changed"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/zones/example.test.":
			w.Header().Set("ETag", `"10"`)
			fmt.Fprint(w, `{"name":"example.test.","kind":"primary","serial":10,"loaded":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	sess := panel.auth.makeSession()
	page := gapRequest(t, panel, sess, http.MethodPost, "/zones/example.test./records/111", url.Values{
		"name": {"www"}, "type": {"TXT"}, "ttl": {"300"},
		"data": {unsaved}, "etag": {`"9"`},
	})
	if !sentPUT {
		t.Fatal("form did not submit record edit")
	}
	if page.Code != http.StatusOK {
		t.Fatalf("unexpected page status: %d", page.Code)
	}
	if !strings.Contains(page.Body.String(), unsaved) {
		t.Fatalf("HTTP 412 discarded manually entered record data; status=%d", page.Code)
	}
}
