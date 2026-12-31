package server

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const signedZone = `{"enabled":true,"source":"api","available":true,"settings":{"algorithm":"ed25519","algorithm_rollover":"automatic","denial":"nsec3","split_keys":true,"zsk_lifetime_days":90,"ksk_lifetime_days":0,"parental_agents":["192.0.2.53:53"]},"status":{"denial":"nsec3","keys":[{"tag":11,"role":"ksk","algorithm":"Ed25519","state":"published","managed":true}],"ds":[]},"parent":[{"tag":11,"algorithm":15,"digest_type":2,"digest":"AABB","record":"example.test. IN DS 11 15 2 AABB","public_key":"PUBLIC=="}],"waiting_for_ds":[{"tag":11,"algorithm":15,"digest_type":2,"digest":"AABB","record":"example.test. IN DS 11 15 2 AABB","public_key":"PUBLIC=="}]}`
const unsignedZone = `{"enabled":false,"source":null,"available":true,"settings":null,"status":null,"parent":[],"waiting_for_ds":[]}`

// signingAPI answers like EasyDNS 0.1.15 and notes what was written.
func signingAPI(log *[]string, zone string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := io.ReadAll(r.Body)
		if r.Method != "GET" {
			*log = append(*log, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		}
		answer := `{}`
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/zones/example.test.":
			answer = `{"name":"example.test.","kind":"primary","loaded":true}`
		case "GET /api/v1/zones/example.test./dnssec", "PUT /api/v1/zones/example.test./dnssec":
			answer = zone
		case "POST /api/v1/zones/example.test./dnssec/ds-seen":
			answer = `{"checked_at_parent":false}`
		case "GET /api/v1/zones/example.test./update-rules":
			answer = `{"items":[{"text":"grant <k>. name a.example.test. A","grant":true,"key":"<k>.","match":"name","name":"a.example.test.","types":["A"],"source":"api"},{"text":"deny * zonesub","grant":false,"key":"*","match":"zonesub","name":null,"types":[],"source":"file"}],"update_keys":[],"update_acl":[],"refused":null}`
		case "GET /api/v1/keys":
			answer = `{"items":[{"name":"router.","algorithm":"hmac-md5","allow_md5":true,"source":"api","editable":true,"used_by":[{"zone":"example.test.","use":"update-rules"}]},{"name":"old.","algorithm":"hmac-sha256","source":"file","editable":false,"used_by":[]}]}`
		case "POST /api/v1/keys", "POST /api/v1/keys/router./rotate":
			answer = `{"name":"router.","algorithm":"hmac-md5","allow_md5":true,"source":"api","editable":true,"used_by":[],"secret":"c2VjcmV0"}`
		case "DELETE /api/v1/keys/router.":
			w.WriteHeader(http.StatusConflict)
			answer = `{"error":{"code":"conflict","message":"the key is in use"}}`
		case "GET /api/v1/dnssec/negative-trust-anchors":
			answer = `{"validation":true,"items":[{"domain":"broken.test.","until":null,"reason":"<b>expired","source":"api"}]}`
		}
		_, _ = io.WriteString(w, answer)
	})
}

func TestZoneSigning(t *testing.T) {
	var log []string
	s := testPanel(t, signingAPI(&log, unsignedZone))
	sess := s.auth.makeSession()
	expect(t, gapRequest(t, s, sess, "GET", "/zones/example.test./dnssec", nil).Body.String(), "This zone is not signed", "Sign this zone", `value="ecdsap256"`)
	w := gapRequest(t, s, sess, "POST", "/zones/example.test./dnssec", url.Values{"first": {"yes"}, "algorithm": {"ed25519"}, "denial": {"nsec"}, "keys": {"two"}})
	if w.Code != http.StatusSeeOther || !strings.HasSuffix(w.Header().Get("Location"), "/dnssec?notice=dnssec-on") {
		t.Fatalf("sign: %d %s", w.Code, w.Header().Get("Location"))
	}
	if len(log) != 1 || log[0] != `PUT /api/v1/zones/example.test./dnssec {"algorithm":"ed25519","denial":"nsec","split_keys":true}` {
		t.Fatalf("written: %q", log)
	}
	expect(t, gapRequest(t, s, sess, "POST", "/zones/example.test./dnssec", url.Values{"algorithm": {"rsa"}}).Body.String(), "Choose an algorithm")

	log = nil
	s = testPanel(t, signingAPI(&log, signedZone))
	sess = s.auth.makeSession()
	expect(t, gapRequest(t, s, sess, "GET", "/zones/example.test./dnssec", nil).Body.String(),
		"The registrar needs a new DS record", "15 (ED25519)", "2 (SHA-256)", "PUBLIC==", `value="ed25519" selected`, `value="90"`, "Stop signing")
	gapRequest(t, s, sess, "POST", "/zones/example.test./dnssec", url.Values{"algorithm": {"ecdsap256"}, "zsk_lifetime_days": {"30"}, "ksk_lifetime_days": {"0"}, "parental_agents": {""}})
	w = gapRequest(t, s, sess, "POST", "/zones/example.test./dnssec/ds-seen", url.Values{"tag": {"11"}})
	if !strings.HasSuffix(w.Header().Get("Location"), "notice=ds-believed") {
		t.Errorf("ds-seen: %d %s", w.Code, w.Header().Get("Location"))
	}
	// Switching off needs the tick
	expect(t, gapRequest(t, s, sess, "GET", "/zones/example.test./dnssec/off", nil).Body.String(), "Wait a day")
	expect(t, gapRequest(t, s, sess, "POST", "/zones/example.test./dnssec/off", url.Values{}).Body.String(), "Tick the box")
	gapRequest(t, s, sess, "POST", "/zones/example.test./dnssec/off", url.Values{"ds_removed": {"yes"}})
	want := []string{
		`PUT /api/v1/zones/example.test./dnssec {"algorithm":"ecdsap256","ksk_lifetime_days":0,"parental_agents":[],"zsk_lifetime_days":30}`,
		`POST /api/v1/zones/example.test./dnssec/ds-seen {"tag":11}`,
		`DELETE /api/v1/zones/example.test./dnssec?ds_removed=true `,
	}
	if strings.Join(log, "\n") != strings.Join(want, "\n") {
		t.Errorf("written: %q", log)
	}
}

func TestUpdateRules(t *testing.T) {
	var log []string
	s := testPanel(t, signingAPI(&log, unsignedZone))
	sess := s.auth.makeSession()
	expect(t, gapRequest(t, s, sess, "GET", "/zones/example.test./updates", nil).Body.String(), "&lt;k&gt;.", "from a file", "every key", "Add rule")
	gapRequest(t, s, sess, "POST", "/zones/example.test./updates", url.Values{"key": {"router."}, "match": {"name"}, "name": {"office"}, "types": {"a, aaaa"}})
	gapRequest(t, s, sess, "POST", "/zones/example.test./updates", url.Values{"remove": {"grant <k>. name a.example.test. A"}})
	expect(t, gapRequest(t, s, sess, "POST", "/zones/example.test./updates", url.Values{"remove": {"deny * zonesub"}}).Body.String(), "does not exist any more")
	expect(t, gapRequest(t, s, sess, "POST", "/zones/example.test./updates", url.Values{"key": {"router."}, "match": {"name"}, "name": {"a; b"}, "types": {"A"}}).Body.String(), "Enter one name")
	if len(log) != 2 || !strings.Contains(log[0], `grant router. name office.example.test. A AAAA"]`) || !strings.HasSuffix(log[1], `{"rules":[]}`) {
		t.Errorf("written: %q", log)
	}
	for in, want := range map[string]string{"@": "example.test.", "office": "office.example.test.", "a.example.test": "a.example.test.", "x.other.": "x.other."} {
		if got := absoluteName(in, "example.test."); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestKeys(t *testing.T) {
	var log []string
	s := testPanel(t, signingAPI(&log, unsignedZone))
	sess := s.auth.makeSession()
	list := gapRequest(t, s, sess, "GET", "/keys", nil)
	expect(t, list.Body.String(), "router.", "may change some records", "New secret", "nothing yet", "from a file")
	if strings.Contains(list.Body.String(), "/keys/delete?name=router") {
		t.Error("a key in use is offered for deleting")
	}
	made := gapRequest(t, s, sess, "POST", "/keys", url.Values{"name": {"router"}, "algorithm": {"hmac-md5"}})
	expect(t, made.Body.String(), "c2VjcmV0", "not shown again", "/tool/dns-update")
	if made.Code != 200 || made.Header().Get("Cache-Control") != "no-store" || made.Header().Get("Location") != "" {
		t.Errorf("the secret may be kept: %d %v", made.Code, made.Header())
	}
	expect(t, gapRequest(t, s, sess, "GET", "/keys/rotate?name=router.", nil).Body.String(), "stops working at once")
	expect(t, gapRequest(t, s, sess, "POST", "/keys/rotate", url.Values{"name": {"router."}}).Body.String(), "New secret for", "c2VjcmV0")
	expect(t, gapRequest(t, s, sess, "POST", "/keys/delete", url.Values{"name": {"router."}}).Body.String(), "The key is in use.")
	if len(log) != 3 || !strings.Contains(log[0], `"allow_md5":true`) || !strings.HasPrefix(log[1], "POST /api/v1/keys/router./rotate") {
		t.Errorf("written: %q", log)
	}
}

func TestDNSSECExceptions(t *testing.T) {
	var log []string
	s := testPanel(t, signingAPI(&log, unsignedZone))
	sess := s.auth.makeSession()
	expect(t, gapRequest(t, s, sess, "GET", "/dnssec-exceptions", nil).Body.String(), "broken.test.", "&lt;b&gt;expired", "until removed")
	gapRequest(t, s, sess, "POST", "/dnssec-exceptions", url.Values{"domain": {"bad.test."}, "minutes": {"60"}, "reason": {"x"}})
	gapRequest(t, s, sess, "POST", "/dnssec-exceptions/remove", url.Values{"domain": {"broken.test."}})
	expect(t, gapRequest(t, s, sess, "POST", "/dnssec-exceptions", url.Values{"domain": {"../keys"}, "minutes": {"60"}}).Body.String(), "Enter one domain")
	if strings.Join(log, "\n") != "PUT /api/v1/dnssec/negative-trust-anchors/bad.test {\"minutes\":60,\"reason\":\"x\"}\nDELETE /api/v1/dnssec/negative-trust-anchors/broken.test " {
		t.Errorf("written: %q", log)
	}
}

func TestSigningOnAnOlderServer(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/zones/example.test." {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"name":"example.test.","kind":"primary","loaded":true}`)
			return
		}
		http.NotFound(w, r)
	}))
	sess := s.auth.makeSession()
	for _, p := range []string{"/keys", "/dnssec-exceptions", "/zones/example.test./dnssec", "/zones/example.test./updates"} {
		expect(t, gapRequest(t, s, sess, "GET", p, nil).Body.String(), "needs EasyDNS 0.1.15 or newer")
	}
}
