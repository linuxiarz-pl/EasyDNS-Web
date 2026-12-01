package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/config"
)

func panelWithNodes(t *testing.T, backendURL, stateDir string) *Server {
	t.Helper()
	dir := t.TempDir()
	pass := filepath.Join(dir, "panel.password")
	key := filepath.Join(dir, "session.key")
	token := filepath.Join(dir, "control.token")
	for file, contents := range map[string]string{pass: "test-password-at-least-16", key: strings.Repeat("a", 64), token: "local-token"} {
		if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(config.Config{Listen: "127.0.0.1:0", APIURL: backendURL, TokenFile: token, PasswordFile: pass, SessionKeyFile: key, Username: "admin", NodesDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func panelRequest(t *testing.T, s *Server, method, path string, form url.Values, nodeCookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	sess := s.auth.makeSession()
	var body string
	if form != nil {
		form.Set("_csrf", s.auth.csrf(strings.Join(strings.Split(sess, ".")[:2], ".")))
		body = form.Encode()
	}
	req := httptest.NewRequest(method, "http://panel.test"+path, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess})
	if nodeCookie != nil {
		req.AddCookie(nodeCookie)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestModePreferenceAndExistingSingleServerUI(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/health":
			fmt.Fprint(w, `{"status":"ok"}`)
		case "/api/v1/status":
			fmt.Fprint(w, `{"version":"0.1.4","mode":"hybrid","uptime_seconds":1080}`)
		case "/readyz":
			fmt.Fprint(w, `{"status":"ready"}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer backend.Close()
	state := t.TempDir()
	s := panelWithNodes(t, backend.URL, state)
	w := panelRequest(t, s, "GET", "/configuration", nil, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), `href="/servers"`) || !strings.Contains(w.Body.String(), "Enable multi-server management") {
		t.Fatalf("single server configuration was changed: %d, body=%s", w.Code, w.Body.String())
	}
	w = panelRequest(t, s, "GET", "/servers", nil, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/configuration?notice=server-inventory-disabled#multi-server-preference" {
		t.Fatalf("disabled inventory should explain how to enable it: %d %s", w.Code, w.Header().Get("Location"))
	}
	w = panelRequest(t, s, "POST", "/configuration/multi-server", url.Values{"enabled": {"on"}}, nil)
	if w.Code != 303 || w.Header().Get("Location") != "/servers?notice=servers-enabled" {
		t.Fatalf("toggle enable failed: %d, %s", w.Code, w.Body.String())
	}
	w = panelRequest(t, s, "GET", "/servers", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Local EasyDNS") || !strings.Contains(w.Body.String(), "Compare zone serials") {
		t.Fatalf("fleet view unavailable: %d, %s", w.Code, w.Body.String())
	}
	w = panelRequest(t, s, "POST", "/configuration/multi-server", url.Values{}, nil)
	if w.Code != 303 {
		t.Fatalf("toggle disable failed: %d", w.Code)
	}
	if s.nodes.Enabled() {
		t.Fatal("fleet still enabled")
	}
	w = panelRequest(t, s, "GET", "/servers", nil, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/configuration?notice=server-inventory-disabled#multi-server-preference" {
		t.Fatalf("disabled inventory must link to configuration: %d %s", w.Code, w.Header().Get("Location"))
	}
	if s.historyDB != nil {
		if err := s.historyDB.Close(); err != nil {
			t.Fatal(err)
		}
	}
	s2 := panelWithNodes(t, backend.URL, state)
	if s2.nodes.Enabled() {
		t.Fatal("disabled setting did not persist after restart")
	}
	w = panelRequest(t, s2, "GET", "/status", nil, nil)
	if w.Code != 200 {
		t.Fatalf("server status unavailable: %d, %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `VERSION</span><strong>0.1.4</strong>`) {
		t.Fatalf("version missing from status strip: %s", w.Body.String())
	}
}

func TestFleetTokenRemainsOnServerAndSelectedTarget(t *testing.T) {
	var remoteBearer string
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/health":
			fmt.Fprint(w, `{"status":"ok"}`)
		case "/api/v1/status":
			fmt.Fprint(w, `{"version":"0.1.4","mode":"local"}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer local.Close()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/status" {
			remoteBearer = r.Header.Get("Authorization")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/health":
			fmt.Fprint(w, `{"status":"ok"}`)
		case "/api/v1/status":
			fmt.Fprint(w, `{"version":"0.1.4","mode":"remote"}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer remote.Close()
	state := t.TempDir()
	s := panelWithNodes(t, local.URL, state)
	if err := s.nodes.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	w := panelRequest(t, s, "POST", "/servers", url.Values{"name": {"dns-secondary-01"}, "role": {"secondary"}, "url": {remote.URL}, "token": {"remote-private-token"}}, nil)
	if w.Code != 303 {
		t.Fatalf("add remote server failed: %d, %s", w.Code, w.Body.String())
	}
	nodes := s.nodes.All()
	if len(nodes) != 2 {
		t.Fatalf("expected 2 servers, got %d", len(nodes))
	}
	w = panelRequest(t, s, "GET", "/servers", nil, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "remote-private-token") {
		t.Fatal("remote token leaked in HTML")
	}
	// A successful context switch uses the remote client's generated control token.
	w = panelRequest(t, s, "POST", "/servers/select", url.Values{"server_id": {nodes[1].ID}, "next": {"/status"}}, nil)
	if w.Code != 303 || w.Header().Get("Location") != "/status" {
		t.Fatalf("failed node selection: %d", w.Code)
	}
	var selected *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == activeNodeCookie {
			selected = c
		}
	}
	if selected == nil || !selected.HttpOnly {
		t.Fatal("no protected server selection cookie")
	}
	w = panelRequest(t, s, "GET", "/status", nil, selected)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "remote</strong>") || remoteBearer != "Bearer remote-private-token" {
		t.Fatalf("remote node not queried: %d bearer=%s", w.Code, remoteBearer)
	}
	if strings.Contains(w.Body.String(), "remote-private-token") {
		t.Fatal("remote bearer appeared in HTML")
	}
}
