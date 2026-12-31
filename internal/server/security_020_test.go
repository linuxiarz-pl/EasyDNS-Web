package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/config"
)

func quietPanel(t *testing.T) *Server {
	return testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{}`)
	}))
}
func tryLogin(s *Server, remote, forwarded, password string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://panel.test/login", strings.NewReader(url.Values{"username": {"admin"}, "password": {password}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = remote
	if forwarded != "" {
		r.Header.Set("X-Forwarded-For", forwarded)
		r.Header.Set("X-Forwarded-Proto", "https")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestLoginLimitBehindTrustedProxy(t *testing.T) {
	s := quietPanel(t)
	s.auth.proxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	for i := 0; i < 9; i++ {
		// The client prepends invented addresses; only the hop added by the proxy counts.
		tryLogin(s, "127.0.0.1:1000", fmt.Sprintf("10.9.9.%d, 198.51.100.7", i), "wrong")
	}
	if w := tryLogin(s, "127.0.0.1:1000", "198.51.100.7", "admin-test-password-long"); w.Code != 429 {
		t.Fatalf("attacker not limited: %d", w.Code)
	}
	w := tryLogin(s, "127.0.0.1:1000", "203.0.113.5", "admin-test-password-long")
	if w.Code != 303 || !w.Result().Cookies()[0].Secure || w.Header().Get("Strict-Transport-Security") == "" {
		t.Fatalf("other client blocked or cookie not Secure: %d %v", w.Code, w.Result().Cookies())
	}
}

func TestForwardedHeadersIgnoredWithoutTrustedProxy(t *testing.T) {
	s := quietPanel(t)
	for i := 0; i < 8; i++ {
		tryLogin(s, "192.0.2.4:1000", fmt.Sprintf("10.9.9.%d", i), "wrong")
	}
	if w := tryLogin(s, "192.0.2.4:1000", "10.1.1.1", "admin-test-password-long"); w.Code != 429 {
		t.Fatalf("forged X-Forwarded-For bypassed the limit: %d", w.Code)
	}
	w := tryLogin(s, "192.0.2.5:1000", "10.1.1.1", "admin-test-password-long")
	if w.Code != 303 || w.Result().Cookies()[0].Secure || w.Header().Get("Strict-Transport-Security") != "" {
		t.Fatalf("X-Forwarded-Proto trusted from anybody: %d", w.Code)
	}
}

func TestParallelLoginAttemptsStayWithinLimit(t *testing.T) {
	s := quietPanel(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.auth.reserveLogin("192.0.2.1") {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != loginAttempts {
		t.Fatalf("%d parallel attempts allowed", allowed)
	}
}

func TestLogoutRevokesCopiedCookieAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	write := func(name, v string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) }))
	defer api.Close()
	cfg := config.Config{Listen: "127.0.0.1:0", APIURL: api.URL, TokenFile: write("t", "token"), PasswordFile: write("p", "admin-test-password-long"), SessionKeyFile: write("k", strings.Repeat("a", 64)), Username: "admin", NodesDir: filepath.Join(dir, "state")}
	open := func() *auth {
		a, err := newAuth(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	s := quietPanel(t)
	s.auth = open()
	one, two, three := s.auth.makeSession(), s.auth.makeSession(), s.auth.makeSession()
	valid := func(a *auth, sess string) bool {
		r := httptest.NewRequest("GET", "http://panel.test/", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
		_, ok := a.parseSession(r)
		return ok
	}
	if w := gapRequest(t, s, one, "POST", "/logout", url.Values{}); w.Code != 303 {
		t.Fatalf("logout %d", w.Code)
	}
	if again := open(); valid(s.auth, one) || valid(again, one) || !valid(again, two) {
		t.Fatal("signed-out session still valid, or another one lost after restart")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "state", "sessions.json"))
	if err != nil || strings.Contains(string(raw), strings.Split(two, ".")[0]) {
		t.Fatalf("session file missing or holds usable ids: %v", err)
	}
	if w := gapRequest(t, s, two, "POST", "/logout-all", url.Values{}); w.Code != 303 || valid(s.auth, two) || valid(open(), three) {
		t.Fatalf("sign out everywhere incomplete: %d", w.Code)
	}
}

func TestBodyLimitAppliesBeforeCSRF(t *testing.T) {
	s := quietPanel(t)
	sess := s.auth.makeSession()
	big := url.Values{"name": {"www"}, "data": {strings.Repeat("x", 20<<10)}}
	if w := gapRequest(t, s, sess, "POST", "/zones/example.test./records", big); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("record form accepted 20 KiB: %d", w.Code)
	}
	if formLimit("/zones/records.test./replace") != 24<<20 || formLimit("/logout") != 64<<10 {
		t.Fatal("wrong form limits")
	}
}

func TestDotZoneNamesAreRejected(t *testing.T) {
	s := quietPanel(t)
	for _, p := range []string{"/zones/%2e%2e/records", "/zones/%2e/records", "/zones/%2e%2e/export"} {
		if w := gapRequest(t, s, s.auth.makeSession(), "GET", p, nil); w.Code == 200 {
			t.Errorf("%s accepted", p)
		}
	}
	c := s.api
	var v any
	if _, err := c.Get(t.Context(), "/api/v1/zones/../stats", &v); err == nil {
		t.Error("client sent a dot segment")
	}
}

func TestBlocklistURLSecretsStayHidden(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/blocklists" {
			fmt.Fprint(w, `{"lists":[{"id":"x","name":"x","url":"https://me:PASS1@feed.example/l.txt?token=SECRET1#SECRET2","enabled":true,"api_managed":true}],"state":{"x":{"ok":false,"message":"GET https://feed.example/l.txt?token=SECRET1 failed"}}}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	for _, look := range []string{"", "classic"} {
		r := httptest.NewRequest("GET", "http://panel.test/blocklists", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: s.auth.makeSession()})
		r.AddCookie(&http.Cookie{Name: lookCookie, Value: look})
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "https://feed.example/l.txt") {
			t.Fatalf("source missing: %d", w.Code)
		}
		for _, secret := range []string{"PASS1", "SECRET1", "SECRET2"} {
			if strings.Contains(body, secret) {
				t.Errorf("%q look shows %s", look, secret)
			}
		}
	}
}

func TestLoginPageHidesUsernameAndNoticesExist(t *testing.T) {
	s := quietPanel(t)
	s.cfg.Username = "configured-operator"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://panel.test/login", nil))
	if strings.Contains(w.Body.String(), "configured-operator") {
		t.Fatal("login page reveals the username")
	}
	for _, n := range []string{"source-updated", "source-deleted", "query-log-updated"} {
		if text, _ := notice(n); text == "" {
			t.Errorf("no text for notice %s", n)
		}
	}
}

func TestBothLooksRenderEveryPage(t *testing.T) {
	s := quietPanel(t)
	for _, look := range []string{"zonefile", "classic"} {
		for _, p := range []string{"/", "/zones", "/zones/new", "/zones/import", "/zones/secondary", "/zones/example.test.", "/zones/example.test./records", "/zones/example.test./records/new", "/zones/example.test./dnssec", "/zones/example.test./transfers", "/zones/example.test./operations", "/upstreams", "/cache", "/query", "/policies", "/blocklists", "/views", "/acl", "/rate-limiting", "/metrics", "/query-log", "/audit", "/status", "/configuration"} {
			r := httptest.NewRequest("GET", "http://panel.test"+p, nil)
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: s.auth.makeSession()})
			r.AddCookie(&http.Cookie{Name: lookCookie, Value: look})
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != 200 || !strings.HasSuffix(strings.TrimSpace(body), "</html>") {
				t.Errorf("%s %s: %d, incomplete page", look, p, w.Code)
			}
			if strings.Contains(body, ` style="`) || strings.Contains(body, "<script>") {
				t.Errorf("%s %s breaks the content security policy", look, p)
			}
		}
	}
}

func TestThemeSwitch(t *testing.T) {
	s := quietPanel(t)
	show := func(cookie string) string {
		r := httptest.NewRequest("GET", "http://panel.test/login", nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: themeCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Body.String()
	}
	for cookie, want := range map[string]string{"": "light", "dark": "dark", `"><script>`: "light"} {
		if !strings.Contains(show(cookie), `data-bs-theme="`+want+`"`) {
			t.Fatalf("cookie %q did not give the %s theme", cookie, want)
		}
	}
	r := httptest.NewRequest("POST", "http://panel.test/theme", strings.NewReader("theme=dark&next=https://evil.test/"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.themeSave(w, r)
	if c := w.Result().Cookies(); len(c) != 1 || c[0].Value != "dark" || strings.Contains(w.Header().Get("Location"), "evil") {
		t.Fatalf("theme not saved safely: %v %q", c, w.Header().Get("Location"))
	}
}
