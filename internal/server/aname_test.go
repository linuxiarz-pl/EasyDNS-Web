package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

// server0114 has one zone; extra is added to its JSON.
func server0114(t *testing.T, kind, extra string, saved *map[string]any) *Server {
	return testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			*saved = nil
			if err := json.NewDecoder(r.Body).Decode(saved); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `{}`)
			return
		}
		switch r.URL.Path {
		case "/api/v1/zones/z.test.":
			fmt.Fprintf(w, `{"name":"z.test.","kind":%q,"serial":5,"loaded":true,"api_managed":true,"settings_etag":"\"e\"",%s}`, kind, extra)
		case "/api/v1/zones/z.test./records":
			fmt.Fprint(w, `{"items":[{"id":"a1","name":"z.test.","type":"ANAME","ttl":300,"data":"cdn.example.net."},{"id":"a2","name":"old.z.test.","type":"ANAME","ttl":300,"data":"gone.example.net."}],"pagination":{"page":1,"per_page":50,"total":2}}`)
		case "/api/v1/zones/z.test./history":
			fmt.Fprint(w, `{"serial":5,"total":1,"kept":100,"items":[{"from_serial":4,"serial":5,"time_unix":1790000000,"added":[{"name":"z.test.","type":"A","ttl":300,"data":"192.0.2.9"}],"added_total":1,"removed":[],"alias_refresh":true}]}`)
		case "/api/v1/query":
			fmt.Fprint(w, `{"rcode":"SERVFAIL","ede":{"code":23,"name":"Network Error","text":"no upstream <answered>"}}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
}

const twoAliases = `"aliases":[{"name":"z.test.","target":"cdn.example.net.","ttl":300,"addresses":["192.0.2.9","2001:db8::9"],"error":null},{"name":"old.z.test.","target":"gone.example.net.","ttl":300,"addresses":[],"error":"no such name"}],"config":{}`

func TestAnameShowsItsAddresses(t *testing.T) {
	s := server0114(t, "primary", twoAliases, nil)
	get := func(path string) string {
		return gapRequest(t, s, s.auth.makeSession(), "GET", path, nil).Body.String()
	}
	body := get("/zones/z.test./records")
	for _, want := range []string{"<span data-value>cdn.example.net.</span>", "now 192.0.2.9, 2001:db8::9", "Lookup failed: no such name", "<option>ANAME</option>"} {
		if !strings.Contains(body, want) {
			t.Errorf("records: missing %q", want)
		}
	}
	if !strings.Contains(get("/zones/z.test./history"), "an ANAME target has new addresses") {
		t.Error("history does not say why the zone changed")
	}
	if !strings.Contains(get("/query?name=x.test&type=A"), "no upstream &lt;answered&gt;") {
		t.Error("the reason of a failed lookup is not shown")
	}
	if p := problem(easydns.Finding{Level: "warning", Code: "alias-unresolved", Name: "z.test.", Detail: "gone.example.net."}, "z.test."); !strings.Contains(p.Text, "gone.example.net has no address") {
		t.Errorf("unexpected text %q", p.Text)
	}
}

func TestAnameIsNotOfferedOnOlderServers(t *testing.T) {
	s := server0114(t, "primary", `"config":{}`, nil)
	for _, path := range []string{"/zones/z.test./records/new", "/zones/z.test./settings"} {
		body := gapRequest(t, s, s.auth.makeSession(), "GET", path, nil).Body.String()
		if strings.Contains(body, "ANAME") || strings.Contains(body, "over TLS") {
			t.Errorf("%s offers what the server cannot do", path)
		}
	}
}

func TestTransfersOverTLSSettings(t *testing.T) {
	var saved map[string]any
	s := server0114(t, "secondary", `"aliases":[],"config":{"primaries":["192.0.2.1:853"],"transfer":{"prefer":"ixfr","timeout":"30s","max_records":1000,"tls":{"name":"ns1.example.net","pin_sha256":["sha256/AAA="]}}}`, &saved)
	sess := s.auth.makeSession()
	body := gapRequest(t, s, sess, "GET", "/zones/z.test./settings", nil).Body.String()
	if !strings.Contains(body, `value="ns1.example.net"`) || !strings.Contains(body, "sha256/AAA=") {
		t.Fatal("TLS settings are not shown")
	}
	form := url.Values{"primaries": {"192.0.2.1:853"}, "transfer_prefer": {"ixfr"}, "transfer_timeout": {"30s"}, "transfer_max_records": {"1000"},
		"transfer_tls_name": {"ns1.example.net"}, "transfer_tls_ca": {"/etc/ca.pem"}, "transfer_tls_pins": {"sha256/AAA=\nsha256/BBB="}}
	post := func() string {
		saved = nil
		return gapRequest(t, s, sess, "POST", "/zones/z.test./settings", form).Body.String()
	}
	post()
	tls, _ := saved["transfer"].(map[string]any)["tls"].(map[string]any)
	if tls["name"] != "ns1.example.net" || tls["ca_file"] != "/etc/ca.pem" || len(tls["pin_sha256"].([]any)) != 2 {
		t.Fatalf("wrong TLS settings %v", saved)
	}
	form.Set("transfer_tls_name", "")
	if !strings.Contains(post(), "need the name in the certificate") || saved != nil {
		t.Error("a CA without a name must not be saved")
	}
	form.Set("transfer_tls_ca", "")
	form.Set("transfer_tls_pins", "")
	post()
	if v, there := saved["transfer"].(map[string]any)["tls"]; !there || v != nil {
		t.Errorf("TLS must be turned off explicitly: %v", saved)
	}

	s = server0114(t, "primary", `"aliases":[],"config":{"transfer_require_tls":true}`, &saved)
	sess = s.auth.makeSession()
	if !strings.Contains(gapRequest(t, s, sess, "GET", "/zones/z.test./settings", nil).Body.String(), `name="transfer_require_tls" value="on" checked`) {
		t.Error("the box is not checked")
	}
	gapRequest(t, s, sess, "POST", "/zones/z.test./settings", url.Values{"journal_size": {"100"}})
	if saved["transfer_require_tls"] != false {
		t.Errorf("an unchecked box must be saved: %v", saved)
	}
}
