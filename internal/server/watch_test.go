package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// watchAPI answers like EasyDNS 0.1.12 and notes what was written.
func watchAPI(log *[]string, until string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := io.ReadAll(r.Body)
		if r.Method != "GET" {
			*log = append(*log, r.Method+" "+r.URL.Path+" "+string(body))
		}
		switch r.URL.Path {
		case "/api/v1/status", "/api/v1/policies":
			_, _ = io.WriteString(w, `{"policy":{},"blocking":{"enabled":true,"paused_until":`+until+`}}`)
		case "/api/v1/stats/top":
			_, _ = io.WriteString(w, `{"enabled":true,"seconds":900,"queries":12000,"sampled_every":1,"clients_anonymized":true,"names":[{"name":"<b>x.test.","count":7000}],"blocked":[{"name":"ads.test.","count":40}],"nxdomain":[],"failed":[],"clients":[{"client":"192.0.2.0/24","count":12000}]}`)
		case "/api/v1/zones/example.test./check":
			_, _ = io.WriteString(w, `{"serial":7,"signed":false,"errors":1,"warnings":1,"findings":[{"level":"error","code":"target-missing","name":"gone.example.test.","detail":"CNAME nowhere.example.test."},{"level":"warning","code":"something-new","name":"example.test.","detail":"x"}],"nameservers":[{"name":"ns.example.test.","resolved":true,"addresses":[{"address":"192.0.2.1","state":"ok","serial":6,"ms":1.5},{"address":"192.0.2.2","state":"no-answer"},{"address":"2001:db8::1","state":"unreachable"}]}],"parent":null,"ds":null,"unchecked":{"names":2,"more_names":false}}`)
		case "/api/v1/records/search":
			_, _ = io.WriteString(w, `{"total":1,"items":[{"id":"ab","name":"www.example.test.","type":"A","ttl":60,"data":"`+r.URL.Query().Get("q")+`","zone":"example.test.","editable":true}]}`)
		case "/api/v1/records/replace":
			var in struct {
				DryRun bool `json:"dry_run"`
			}
			_ = json.Unmarshal(body, &in)
			tail := `"new_serial":8`
			if in.DryRun {
				tail = `"new_serial":null`
			}
			d, _ := json.Marshal(in.DryRun)
			_, _ = io.WriteString(w, `{"dry_run":`+string(d)+`,"records":1,"failed":0,"zones":[{"zone":"example.test.","serial":7,`+tail+`,"records":[{"before":{"name":"www.example.test.","ttl":60,"type":"A","data":"192.0.2.1"},"after":{"name":"www.example.test.","ttl":60,"type":"A","data":"192.0.2.9"}}]}],"other":[{"id":"cd","name":"example.test.","type":"TXT","ttl":60,"data":"v=spf1 ip4:192.0.2.1","zone":"example.test.","reason":"type"}]}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	})
}

func expect(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(body, s) {
			t.Errorf("no %q in\n%s", s, body)
		}
	}
}

func TestActivityAndPause(t *testing.T) {
	var log []string
	s := testPanel(t, watchAPI(&log, "null"))
	get := func(path string) string {
		return gapRequest(t, s, s.auth.makeSession(), "GET", path, nil).Body.String()
	}
	body := get("/activity?minutes=5")
	expect(t, body, "12,000 queries", "&lt;b&gt;x.test.", "ads.test.", "192.0.2.0/24", `action="/activity/allow"`, `action="/policies/pause"`, "counted by network", `data-live="10"`)
	if strings.Contains(body, "Blocking is paused") {
		t.Error("shown as paused")
	}
	w := gapRequest(t, s, s.auth.makeSession(), "POST", "/activity/allow", url.Values{"name": {"ads.test."}})
	if w.Code != 303 || len(log) != 1 || log[0] != `POST /api/v1/policies/allowlist {"domain":"ads.test"}` {
		t.Fatal(w.Code, log)
	}
	for form, want := range map[string]string{"15": `POST /api/v1/policies/pause {"minutes":15}`, "0": "DELETE /api/v1/policies/pause "} {
		log = nil
		w := gapRequest(t, s, s.auth.makeSession(), "POST", "/policies/pause", url.Values{"minutes": {form}, "next": {"/activity"}})
		if w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), "/activity?") || len(log) != 1 || log[0] != want {
			t.Fatal(w.Code, w.Header(), log)
		}
	}
	for _, bad := range []string{"", "-1", "1441", "x"} {
		if w := gapRequest(t, s, s.auth.makeSession(), "POST", "/policies/pause", url.Values{"minutes": {bad}, "next": {"//evil.test"}}); w.Code != 400 {
			t.Fatal(bad, w.Code)
		}
	}
	paused := testPanel(t, watchAPI(&log, "4102444800"))
	for path, next := range map[string]string{"/": "/", "/activity": "/activity", "/policies": "/policies"} {
		expect(t, gapRequest(t, paused, paused.auth.makeSession(), "GET", path, nil).Body.String(), "Blocking is paused until", `name="next" value="`+next+`"`)
	}
}

func TestZoneCheckSearchAndReplace(t *testing.T) {
	var log []string
	s := testPanel(t, watchAPI(&log, "null"))
	get := func(path string) string {
		return gapRequest(t, s, s.auth.makeSession(), "GET", path, nil).Body.String()
	}
	expect(t, get("/zones/example.test./check"), "1 mistake, 1 warning", "CNAME nowhere.example.test does not exist.", "something-new x", "<mark>6</mark>", "no answer", "not checked, no route", "parent zone could not be asked", "2 names outside this zone")
	expect(t, get("/records?q=192.0.2.1"), "1 record<", "/zones/example.test./records/ab/edit", "/records/replace?from=192.0.2.1")
	if b := get("/records"); strings.Contains(b, "Nothing found") {
		t.Error("searched for nothing")
	}
	log = nil
	expect(t, get("/records/replace?from=192.0.2.1&to=192.0.2.9"), "1 record would change", "- www 60 A 192.0.2.1", `value="7 example.test."`, "v=spf1 ip4:192.0.2.1")
	if len(log) != 1 || !strings.Contains(log[0], `"dry_run":true`) {
		t.Fatal(log)
	}
	form := url.Values{"from": {"192.0.2.1"}, "to": {"192.0.2.9"}}
	w := gapRequest(t, s, s.auth.makeSession(), "POST", "/records/replace", form)
	expect(t, w.Body.String(), "Choose at least one zone")
	if !strings.Contains(log[1], `"dry_run":true`) {
		t.Fatal("changed zones nobody ticked", log)
	}
	form.Set("zone", "7 example.test.")
	w = gapRequest(t, s, s.auth.makeSession(), "POST", "/records/replace", form)
	expect(t, w.Body.String(), "1 record changed", "serial 8")
	if log[2] != `POST /api/v1/records/replace {"dry_run":false,"from":"192.0.2.1","to":"192.0.2.9","zones":[{"name":"example.test.","serial":7}]}` {
		t.Fatal(log[2])
	}
}

func TestNewPagesOnOlderServers(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/status" && !strings.HasSuffix(r.URL.Path, "example.test.") {
			w.WriteHeader(404)
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	for _, path := range []string{"/activity", "/zones/example.test./check", "/records?q=x", "/records/replace?from=a.test&to=b.test"} {
		expect(t, gapRequest(t, s, s.auth.makeSession(), "GET", path, nil).Body.String(), "needs EasyDNS 0.1.12")
	}
}
