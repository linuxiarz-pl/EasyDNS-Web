package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

func testSignedRecordPanel(t *testing.T) *Server {
	t.Helper()
	all := make([]easydns.Record, 0, 1155)
	// More DNSSEC records than one native API page: hiding only 50 rendered
	// rows would yield empty pages and make ordinary records inaccessible.
	for i := 0; i < 1100; i++ {
		all = append(all, easydns.Record{ID: fmt.Sprintf("sig-%d", i), Name: "example.com.", Type: "RRSIG", TTL: 300, Data: "signature-data"})
	}
	for i := 0; i < 55; i++ {
		all = append(all, easydns.Record{ID: fmt.Sprintf("a-%d", i), Name: fmt.Sprintf("www%02d.example.com.", i), Type: "A", TTL: 300, Data: "192.0.2.10"})
	}
	return testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/zones/example.com.":
			fmt.Fprint(w, `{"name":"example.com.","kind":"primary","loaded":true,"records":1155,"dnssec":{"denial":"nsec3"}}`)
		case r.URL.Path == "/api/v1/zones/example.com./records":
			q := r.URL.Query()
			filtered := make([]easydns.Record, 0, len(all))
			for _, rec := range all {
				if q.Get("name") != "" && !strings.HasPrefix(strings.ToLower(rec.Name), strings.ToLower(q.Get("name"))) {
					continue
				}
				if q.Get("type") != "" && !strings.EqualFold(rec.Type, q.Get("type")) {
					continue
				}
				filtered = append(filtered, rec)
			}
			per, _ := strconv.Atoi(q.Get("per_page"))
			if per <= 0 {
				per = 100
			}
			if per > 1000 {
				per = 1000
			}
			page, _ := strconv.Atoi(q.Get("page"))
			if page < 1 {
				page = 1
			}
			first := (page - 1) * per
			if first > len(filtered) {
				first = len(filtered)
			}
			last := first + per
			if last > len(filtered) {
				last = len(filtered)
			}
			w.Header().Set("ETag", `"42"`)
			_ = json.NewEncoder(w).Encode(easydns.Page[easydns.Record]{Items: filtered[first:last], Pagination: easydns.Pagination{Page: page, PerPage: per, Total: len(filtered)}})
		default:
			http.NotFound(w, r)
		}
	}))
}

func getSignedRecords(t *testing.T, s *Server, path string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://panel.test"+path, nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: s.auth.makeSession()})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	return w.Body.String()
}

func recordPaginationLink(t *testing.T, body, text string) string {
	t.Helper()
	re := regexp.MustCompile(`href="([^"]+)"[^>]*>` + regexp.QuoteMeta(text) + `</a>`)
	found := re.FindStringSubmatch(body)
	if len(found) != 2 {
		t.Fatalf("missing %s navigation link", text)
	}
	return html.UnescapeString(found[1])
}

func TestSignedZoneRecordCheckboxFiltersBeforePagination(t *testing.T) {
	s := testSignedRecordPanel(t)
	base := "/zones/example.com./records"
	before := getSignedRecords(t, s, base+"?hide_dnssec=0")
	if !strings.Contains(before, `name="hide_dnssec"`) || !strings.Contains(before, "signature-data") {
		t.Fatal("with the box unchecked all records must be shown")
	}
	if next := recordPaginationLink(t, before, "Next"); !strings.Contains(next, "hide_dnssec=0") {
		t.Fatalf("next link must keep the box unchecked: %s", next)
	}
	if both := getSignedRecords(t, s, base+"?hide_dnssec=0&hide_dnssec=1"); strings.Contains(both, "signature-data") {
		t.Fatal("the form with the box checked must hide DNSSEC records")
	}
	first := getSignedRecords(t, s, base) // hidden by default
	if strings.Contains(first, "signature-data") || strings.Count(first, "192.0.2.10") != 50 || !strings.Contains(first, "total before DNSSEC filtering") {
		t.Fatalf("DNSSEC filter must fill page with non-DNSSEC entries: %d A rows", strings.Count(first, "192.0.2.10"))
	}
	next := recordPaginationLink(t, first, "Next")
	if !strings.Contains(next, "hide_dnssec=1") || !strings.Contains(next, "cursor=") || !strings.Contains(next, "page=2") {
		t.Fatalf("next link must retain the filter and cursor: %s", next)
	}
	second := getSignedRecords(t, s, next)
	if strings.Count(second, "192.0.2.10") != 5 || strings.Contains(second, "signature-data") {
		t.Fatalf("wrong second page: %d A rows", strings.Count(second, "192.0.2.10"))
	}
	previous := recordPaginationLink(t, second, "Previous")
	if !strings.Contains(previous, "hide_dnssec=1") || !strings.Contains(previous, "page=1") {
		t.Fatalf("previous page lost filter state: %s", previous)
	}
	again := getSignedRecords(t, s, previous)
	if strings.Count(again, "192.0.2.10") != 50 {
		t.Fatal("back navigation did not restore first visible page")
	}
}

func TestDNSSECCheckboxPreservesNameAndTypeSearch(t *testing.T) {
	s := testSignedRecordPanel(t)
	raw := "/zones/example.com./records?hide_dnssec=1&name=www&type=A"
	first := getSignedRecords(t, s, raw)
	if strings.Count(first, "192.0.2.10") != 50 || !strings.Contains(first, `value="www"`) {
		t.Fatal("record search options were lost")
	}
	next := recordPaginationLink(t, first, "Next")
	vals, err := url.Parse(next)
	if err != nil || vals.Query().Get("type") != "A" || vals.Query().Get("name") != "www" || vals.Query().Get("hide_dnssec") != "1" {
		t.Fatalf("record type/name filters lost in next link: %s, %v", next, err)
	}
	signatures := getSignedRecords(t, s, "/zones/example.com./records?hide_dnssec=1&type=RRSIG")
	if !strings.Contains(signatures, "signature-data") {
		t.Fatal("a DNSSEC type chosen by the user must be shown")
	}
	for _, typ := range []string{"RRSIG", "NSEC", "NSEC3", "NSEC3PARAM", "DNSKEY", "DS", "CDS", "CDNSKEY"} {
		if !isDNSSECRecordType(typ) {
			t.Fatalf("DNSSEC record type %s was missed", typ)
		}
	}
	if isDNSSECRecordType("TLSA") || isDNSSECRecordType("SOA") {
		t.Fatal("non-DNSSEC data records were excluded")
	}
}

func TestServersInventoryDeepLinks(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/status" {
			fmt.Fprint(w, `{"version":"0.1.4","roles":{"primary":1}}`)
			return
		}
		fmt.Fprint(w, `{"status":"ok"}`)
	}))
	defer api.Close()
	s := panelWithNodes(t, api.URL, t.TempDir())
	if err := s.nodes.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	secondary, err := s.nodes.Add("secondary-test", "secondary", api.URL, "test-bearer")
	if err != nil {
		t.Fatal(err)
	}
	body := getSignedRecords(t, s, "/servers")
	for _, expected := range []string{
		`id="server-inventory"`, `href="/servers#server-inventory"`,
		`id="server-local"`, `href="/servers#server-local"`,
		`id="server-` + secondary.ID + `"`, `href="/servers#server-` + secondary.ID + `"`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("missing working inventory anchor: %s", expected)
		}
	}
	status := getSignedRecords(t, s, "/status")
	if !strings.Contains(status, `href="/servers#server-inventory"`) {
		t.Fatal("server status does not offer a reachable inventory link")
	}
}
