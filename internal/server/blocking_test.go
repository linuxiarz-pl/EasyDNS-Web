package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestIsItBlocked(t *testing.T) {
	var asked url.Values
	answer := `{"name":"ads.test.","type":"AAAA","client":"192.0.2.5","decision":"blocked","protection_enabled":true,"paused_until":null,"client_policy":{"name":"kids"},"match":{"list":"<b>ADS","rule":"*.test","category":"ads","action":"nxdomain"}}`
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/policies/effective" {
			asked = r.URL.Query()
			fmt.Fprint(w, answer)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	get := func(q string) string {
		return gapRequest(t, s, s.auth.makeSession(), "GET", "/blocked"+q, nil).Body.String()
	}
	if body := get(""); asked != nil || strings.Contains(body, "Enter a name") {
		t.Fatal("an empty form asks the server or complains")
	}
	expect(t, get("?name=ads.test&type=aaaa&client=::ffff:192.0.2.5"), "Yes, it is blocked", "&lt;b&gt;ADS", "(ads)", "*.test", "kids", "Allow this name")
	if asked.Get("client") != "192.0.2.5" || asked.Get("type") != "AAAA" {
		t.Fatalf("asked %v", asked)
	}
	answer = strings.Replace(answer, `"paused_until":null`, `"paused_until":1900000000`, 1)
	expect(t, get("?name=ads.test&client=192.0.2.5"), "Not now, but it will be", "paused until")
	answer = `{"name":"ok.test.","type":"A","client":"192.0.2.5","decision":"allowed","protection_enabled":false,"client_policy":null}`
	expect(t, get("?name=ok.test&client=192.0.2.5"), "No, it is not blocked", "switched off", "general policy")
	asked = nil
	expect(t, get("?name=ok.test&client=192.0.2.0/24"), "address of one client")
	expect(t, get("?client=192.0.2.1"), "Enter a name")
	if asked != nil {
		t.Fatal("a wrong form reached the server")
	}
	w := gapRequest(t, s, s.auth.makeSession(), "POST", "/activity/allow", url.Values{"name": {"ads.test."}, "next": {"/blocked"}, "type": {"A"}, "client": {"192.0.2.5"}})
	if l := w.Header().Get("Location"); w.Code != 303 || !strings.HasPrefix(l, "/blocked?") || !strings.Contains(l, "name=ads.test") {
		t.Fatalf("%d %s", w.Code, l)
	}
}

func TestSourceCheck(t *testing.T) {
	code, answer := 200, `{"stats":{"allowed":["a"],"blocked":["b","c","d"],"duplicates":4,"parsed":8,"rejected":1,"unsupported":2},"valid":true}`
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/blocklists/ads":
			fmt.Fprint(w, `{"source":{"id":"ads","name":"ADS","url":"https://x.test/l","enabled":true},"state":{"last_success":1700000000,"message":"ok"},"next_refresh":1900000000}`)
		case "/api/v1/blocklists/ads/validate":
			w.WriteHeader(code)
			fmt.Fprint(w, answer)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	}))
	check := func() string {
		return gapRequest(t, s, s.auth.makeSession(), "POST", "/blocklists/sources/ads/check", url.Values{}).Body.String()
	}
	expect(t, check(), "Check of ADS", "some lines do not", "<td>3</td>", "1, left out", "2, left out", "Download it again")
	answer = answer[:len(answer)-20]
	expect(t, check(), "decode EasyDNS response")
	code, answer = 409, `{"error":{"status":409,"message":"source not downloaded"}}`
	expect(t, check(), "cannot be used", "source not downloaded")
}

// A list larger than the limit of ordinary answers is counted, not refused.
func TestSourceCheckLargeList(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/validate") {
			fmt.Fprint(w, `{"source":{"id":"big","name":"Big"}}`)
			return
		}
		fmt.Fprint(w, `{"stats":{"allowed":[],"blocked":["first"`)
		part := strings.Repeat(`,"`+strings.Repeat("x", 97)+`"`, 1000)
		for range 200 {
			fmt.Fprint(w, part)
		}
		fmt.Fprint(w, `],"duplicates":0,"parsed":200001,"rejected":0,"unsupported":0},"valid":true}`)
	}))
	expect(t, gapRequest(t, s, s.auth.makeSession(), "POST", "/blocklists/sources/big/check", url.Values{}).Body.String(), "200,001", "The list is fine")
}

func TestListIntervalTypesAndForce(t *testing.T) {
	sent := map[string]map[string]any{}
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			sent[r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1")] = body
		}
		switch r.URL.Path {
		case "/api/v1/blocklists":
			fmt.Fprint(w, `{"lists":[{"id":"ads","name":"ADS","enabled":true,"api_managed":true,"types":["AAAA"],"update_interval":"43200s"}],"loaded":[],"rules":1,"update_interval":"86400s","state":{"ads":{"ok":true,"parsed":1234}}}`)
		case "/api/v1/blocklists/ads":
			fmt.Fprint(w, `{"source":{"id":"ads","name":"ADS","enabled":true,"types":["AAAA","HTTPS"],"update_interval":"43200s"},"api_managed":true}`)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	}))
	session := s.auth.makeSession()
	do := func(method, path string, form url.Values) (int, string) {
		w := gapRequest(t, s, session, method, path, form)
		return w.Code, w.Body.String()
	}
	_, body := do("GET", "/blocklists", nil)
	expect(t, body, `value="1d"`, ">12h<", "only AAAA", "1,234", "/blocklists/sources/ads/check", "even if unchanged")
	_, body = do("GET", "/blocklists/sources/ads/edit", nil)
	expect(t, body, `value="AAAA HTTPS"`, `value="12h"`)

	for _, bad := range []string{"", "1w", "-1h", "1h2m"} {
		if code, _ := do("POST", "/blocklists/interval", url.Values{"update_interval": {bad}}); code != 400 {
			t.Errorf("interval %q: %d", bad, code)
		}
	}
	do("POST", "/blocklists/interval", url.Values{"update_interval": {"12 h"}})
	if b := sent["PUT /policies"]; len(b) != 1 || b["update_interval"] != "12h" {
		t.Errorf("interval sent %v", b)
	}
	do("POST", "/blocklists/sources/ads/edit", url.Values{"name": {"ADS"}, "types": {"aaaa, https"}})
	if b := sent["PATCH /blocklists/ads"]; fmt.Sprint(b["types"]) != "[AAAA HTTPS]" {
		t.Errorf("types sent %v", b)
	}
	do("POST", "/blocklists/sources/ads/edit", url.Values{"name": {"ADS"}, "types": {""}})
	if b := sent["PATCH /blocklists/ads"]; fmt.Sprint(b["types"]) != "[]" {
		t.Errorf("types not cleared: %v", b)
	}
	delete(sent, "PATCH /blocklists/ads")
	_, body = do("POST", "/blocklists/sources/ads/edit", url.Values{"name": {"ADS"}, "types": {"A;B"}})
	expect(t, body, "Write record types", `value="A;B"`)
	if sent["PATCH /blocklists/ads"] != nil {
		t.Error("wrong types reached the server")
	}
	do("POST", "/blocklists/sources/ads/refresh", url.Values{"force": {"true"}})
	do("POST", "/blocklists/refresh-all", url.Values{"force": {"true"}})
	if sent["POST /blocklists/ads/refresh"]["force"] != true || sent["POST /blocklists/refresh"]["force"] != true {
		t.Errorf("force not sent: %v", sent)
	}
}
