package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// newServer is an EasyDNS 0.1.11 stand-in with two changes in its journal.
func newServer(t *testing.T, log *[]string, status int) *Server {
	return testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"12"`)
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			*log = append(*log, r.URL.Path+" "+r.Header.Get("If-Match")+" "+string(body))
			w.WriteHeader(status)
			fmt.Fprint(w, `{"serial":13,"error":{"message":"change 2: refused by test"}}`)
			return
		}
		switch r.URL.Path {
		case "/api/v1/zones/example.test.":
			fmt.Fprint(w, `{"name":"example.test.","kind":"primary","serial":12,"loaded":true,"queries":1234,"dnssec":{"denial":"nsec"}}`)
		case "/api/v1/zones/example.test./records":
			fmt.Fprint(w, `{"items":[{"id":"s1","name":"example.test.","type":"RRSIG","ttl":60,"data":"sig"},{"id":"aa","name":"www.example.test.","type":"A","ttl":300,"data":"192.0.2.77"}],"pagination":{"page":1,"per_page":50,"total":2}}`)
		case "/api/v1/zones/example.test./history":
			fmt.Fprint(w, `{"serial":12,"total":2,"kept":1000,"items":[
			 {"from_serial":11,"serial":12,"time_unix":1790000000,"removed":[{"name":"www.example.test.","type":"A","ttl":60,"data":"192.0.2.1"}],"removed_total":1,"added":[{"name":"www.example.test.","type":"A","ttl":300,"data":"192.0.2.1"},{"name":"tmp.example.test.","type":"A","ttl":60,"data":"192.0.2.9"}],"added_total":2,"dnssec_records":4},
			 {"from_serial":10,"serial":11,"time_unix":null,"removed":[{"name":"tmp.example.test.","type":"A","ttl":60,"data":"192.0.2.9"},{"name":"<old>.example.test.","type":"A","ttl":60,"data":"192.0.2.3"}],"removed_total":2,"added":[],"added_total":0,"dnssec_records":0}]}`)
		case "/api/v1/audit":
			fmt.Fprint(w, `{"items":[{"action":"records-batch","actor":"anna","target":"example.test.","result":"ok","detail":"+2 -1 serial 12"},{"action":"dns-update","actor":"tsig:k","target":"example.test.","result":"ok","detail":"applied (+0 -2 serial Some(11))"},{"action":"record-add","actor":"eve","target":"other.test.","result":"ok","detail":"+1 -0 serial 12"}]}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
}

func TestHistoryShowsWhoChangedWhat(t *testing.T) {
	s := newServer(t, nil, 200)
	body := gapRequest(t, s, s.auth.makeSession(), "GET", "/zones/example.test./history", nil).Body.String()
	for _, want := range []string{"saved together by anna", "dynamic update by tsig:k", "- www 60 A 192.0.2.1", "+ www 300 A 192.0.2.1", "&lt;old&gt; 60 A", "restore?serial=11", "restore?serial=10", "current version"} {
		if !strings.Contains(strings.ReplaceAll(body, "&#43;", "+"), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "restore?serial=12") || strings.Contains(body, "eve") {
		t.Error("the current version cannot be restored; other zones do not belong here")
	}
	body = gapRequest(t, s, s.auth.makeSession(), "GET", "/zones/example.test./records", nil).Body.String()
	if strings.Contains(body, "/records/s1/edit") || !strings.Contains(body, "/records/aa/edit") {
		t.Error("only the operator's records can be edited")
	}
}

func TestRestorePlanAddsUpLaterChanges(t *testing.T) {
	s := newServer(t, nil, 200)
	h, err := s.readHistory(t.Context(), "example.test.")
	if err != nil {
		t.Fatal(err)
	}
	for serial, want := range map[uint32]string{
		11: "- tmp 60 A 192.0.2.9|- www 300 A 192.0.2.1|+ www 60 A 192.0.2.1",
		// tmp was there, went away and came back: nothing to do
		10: "+ <old> 60 A 192.0.2.3|- www 300 A 192.0.2.1|+ www 60 A 192.0.2.1",
	} {
		plan, ok := restorePlan(h, serial, "example.test.")
		var got []string
		for _, l := range plan.Lines {
			got = append(got, l.Sign+" "+l.Text)
		}
		if !ok || strings.Join(got, "|") != want || plan.Undone != int(12-serial) {
			t.Errorf("%d: %v %v", serial, ok, got)
		}
	}
	for _, serial := range []uint32{12, 9} {
		if _, ok := restorePlan(h, serial, "example.test."); ok {
			t.Errorf("%d accepted", serial)
		}
	}
}

func TestRestoreIsConfirmedAndGuarded(t *testing.T) {
	var log []string
	s := newServer(t, &log, 200)
	body := gapRequest(t, s, s.auth.makeSession(), "GET", "/zones/example.test./restore?serial=11", nil).Body.String()
	if len(log) != 0 || !strings.Contains(body, "Restore this version") || !strings.Contains(body, "- tmp 60 A") {
		t.Fatalf("no confirmation: %v", log)
	}
	w := gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./restore", url.Values{"serial": {"11"}, "etag": {`"12"`}})
	if w.Code != 303 || len(log) != 1 || log[0] != `/api/v1/zones/example.test./restore "12" {"serial":11}` {
		t.Fatalf("%d %v", w.Code, log)
	}
	s = newServer(t, &log, http.StatusPreconditionFailed)
	w = gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./restore", url.Values{"serial": {"11"}, "etag": {`"8"`}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "somebody else changed the zone") {
		t.Fatal("conflict not shown")
	}
}

func TestBatchIsOneRequest(t *testing.T) {
	var log []string
	s := newServer(t, &log, 200)
	w := gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./records/batch", url.Values{"etag": {`"12"`}, "changes": {threeChanges}})
	var sent struct{ Changes []RecordChange }
	if w.Code != 303 || len(log) != 1 || json.Unmarshal([]byte(log[0][strings.Index(log[0], "{"):]), &sent) != nil || len(sent.Changes) != 3 || sent.Changes[0].Type != "A" {
		t.Fatalf("%d %v", w.Code, log)
	}
	// refused: everything stays marked, nothing is sent again one by one
	log = nil
	s = newServer(t, &log, http.StatusUnprocessableEntity)
	body := gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./records/batch", url.Values{"etag": {`"12"`}, "changes": {threeChanges}}).Body.String()
	if len(log) != 1 || !strings.Contains(body, "Nothing was saved") || !strings.Contains(body, "change 2: refused by test") || !strings.Contains(body, "192.0.2.40") || !strings.Contains(body, "&#34;bb&#34;") {
		t.Fatalf("%v", log)
	}
}

func TestTextWithoutQuotesIsOneString(t *testing.T) {
	long := strings.Repeat("ż", 130) // 260 bytes
	for in, want := range map[string]string{
		"v=spf1 mx -all": `"v=spf1 mx -all"`,
		`"a b" "c"`:      `"a b" "c"`,
		long:             `"` + long[:254] + `" "` + long[254:] + `"`,
	} {
		if got := recordData("txt", in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if got := recordData("MX", " 10 mail "); got != "10 mail" {
		t.Error(got)
	}
	// both ways of saving go through it
	var log []string
	s := newServer(t, &log, 200)
	form := url.Values{"etag": {`"12"`}, "name": {"@"}, "type": {"TXT"}, "ttl": {"60"}, "data": {"v=spf1 mx -all"}}
	gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./records", form)
	gapRequest(t, s, s.auth.makeSession(), "POST", "/zones/example.test./records/batch", url.Values{"etag": {`"12"`}, "changes": {`[{"op":"add","name":"@","type":"TXT","ttl":60,"data":"v=spf1 mx -all"}]`}})
	if len(log) != 2 || !strings.Contains(log[0], `"data":"\"v=spf1 mx -all\""`) || !strings.Contains(log[1], `"data":"\"v=spf1 mx -all\""`) {
		t.Fatalf("%v", log)
	}
}
