package server

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// batchPanel is an EasyDNS stand-in with one serial; failAt makes that write
// (counted from 1) answer with the given status.
func batchPanel(t *testing.T, log *[]string, failAt, status int) *Server {
	serial := 9
	return testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("ETag", fmt.Sprintf(`"%d"`, serial))
			switch {
			case strings.HasSuffix(r.URL.Path, "/records"):
				fmt.Fprint(w, `{"items":[{"id":"aa","name":"www.example.test.","type":"A","ttl":300,"data":"192.0.2.77"}],"pagination":{"page":1,"per_page":50,"total":1}}`)
			case r.URL.Path == "/api/v1/zones/example.test.":
				fmt.Fprint(w, `{"name":"example.test.","kind":"primary","serial":9,"loaded":true}`)
			default:
				fmt.Fprint(w, `{}`)
			}
			return
		}
		if strings.HasSuffix(r.URL.Path, "/records/batch") { // as EasyDNS 0.1.10 answers
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		*log = append(*log, r.Method+" "+r.URL.Path+" "+r.Header.Get("If-Match")+" "+string(body))
		if len(*log) == failAt {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"error":{"message":"refused by test"}}`)
			return
		}
		if r.Header.Get("If-Match") != fmt.Sprintf(`"%d"`, serial) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		serial++
		w.Header().Set("ETag", fmt.Sprintf(`"%d"`, serial))
		fmt.Fprint(w, `{}`)
	}))
}

const threeChanges = `[{"op":"add","name":"api","type":"a","ttl":300,"data":"192.0.2.40"},{"op":"update","id":"aa","name":"www","type":"A","ttl":60,"data":"192.0.2.78"},{"op":"delete","id":"bb"}]`

func TestBatchOnOlderServerSavesInOrderWithChainedSerial(t *testing.T) {
	var log []string
	s := batchPanel(t, &log, 0, 0)
	w := gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./records/batch", url.Values{"etag": {`"9"`}, "changes": {threeChanges}})
	if w.Code != 303 || len(log) != 3 {
		t.Fatalf("%d %v", w.Code, log)
	}
	for i, want := range []string{`DELETE /api/v1/zones/example.test./records/bb "9"`, `PUT /api/v1/zones/example.test./records/aa "10"`, `POST /api/v1/zones/example.test./records "11"`} {
		if !strings.HasPrefix(log[i], want) {
			t.Errorf("write %d: %s", i, log[i])
		}
	}
}

func TestBatchOnOlderServerStopsAndKeepsUnsavedChanges(t *testing.T) {
	for _, status := range []int{http.StatusPreconditionFailed, http.StatusUnprocessableEntity} {
		var log []string
		s := batchPanel(t, &log, 2, status)
		w := gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./records/batch", url.Values{"etag": {`"9"`}, "changes": {threeChanges}})
		body := w.Body.String()
		if len(log) != 2 || !strings.Contains(body, "Saved 1 of 3 changes") || !strings.Contains(body, "192.0.2.78") || !strings.Contains(body, "192.0.2.40") || strings.Contains(body, "&#34;bb&#34;") {
			t.Fatalf("status %d: log %v", status, log)
		}
	}
}

func TestBatchRejectsBadInputBeforeWriting(t *testing.T) {
	var log []string
	s := batchPanel(t, &log, 0, 0)
	for _, bad := range []string{"", "[]", "{", `[{"op":"update","name":"a","type":"A","data":"x"}]`, `[{"op":"add","name":"@","type":"SOA","data":"x"}]`, `[{"op":"add","name":"","type":"A","data":"x"}]`, "[" + strings.Repeat(`{"op":"delete","id":"a"},`, 100) + `{"op":"delete","id":"a"}]`} {
		w := gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./records/batch", url.Values{"etag": {`"9"`}, "changes": {bad}})
		if !strings.Contains(w.Body.String(), "Nothing was saved") {
			t.Errorf("%.60s accepted: %d", bad, w.Code)
		}
	}
	if len(log) != 0 {
		t.Fatalf("wrote %v", log)
	}
}

func TestRelativeNames(t *testing.T) {
	for in, want := range map[string]string{"example.test.": "@", "www.example.test.": "www", "a.b.Example.test.": "a.b", "myexample.test.": "myexample.test.", "www": "www"} {
		if got := relativeName(in, "example.test."); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestStartPagePutsLateZonesFirst(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/zones" {
			fmt.Fprint(w, `{"items":[{"name":"fine.test.","kind":"primary","loaded":true},{"name":"late.test.","kind":"secondary","loaded":true,"status":{"expires_at_unix":4000000000,"last_error":"timeout"}}],"pagination":{"page":1,"per_page":500,"total":2}}`)
			return
		}
		fmt.Fprint(w, `{"status":"ok"}`)
	}))
	var d PageData
	s.startPage(t.Context(), &d)
	if len(d.StartZones) != 2 || d.StartZones[0].Name != "late.test." || !strings.HasPrefix(d.StartZones[0].Next, "expires in ") || d.LateTotal != 1 || d.PrimaryTotal != 1 {
		t.Fatalf("%+v", d.StartZones)
	}
}
