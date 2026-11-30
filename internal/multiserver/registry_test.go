package multiserver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeEasyDNS(t *testing.T, secret string, serial uint32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/health" && r.Header.Get("Authorization") != "Bearer "+secret {
			http.Error(w, `{"error":{"status":401,"message":"unauthorized"}}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/health":
			fmt.Fprint(w, `{"status":"ok","expired_zones":[]}`)
		case "/api/v1/status":
			fmt.Fprint(w, `{"version":"0.1.4","mode":"hybrid","roles":{"primary":1,"secondary":2},"uptime_seconds":10}`)
		case "/api/v1/zones/example.com.":
			fmt.Fprintf(w, `{"name":"example.com.","kind":"primary","serial":%d,"loaded":true,"records":2}`, serial)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestOptionalRegistryAndPersistence(t *testing.T) {
	local := fakeEasyDNS(t, "local-secret", 25)
	remote := fakeEasyDNS(t, "remote-secret", 24)
	defer local.Close()
	defer remote.Close()
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "control.token")
	if err := os.WriteFile(tokenPath, []byte("local-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reg, err := New(false, dir, local.URL, tokenPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if reg.Enabled() {
		t.Fatal("default must be single-server")
	}
	if _, err := reg.Add("node-two", RoleSecondary, remote.URL, "remote-secret"); err == nil {
		t.Fatal("add permitted while disabled")
	}
	if err := reg.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if !reg.Enabled() {
		t.Fatal("setting did not enable fleet")
	}
	node, err := reg.Add("node-two", RoleSecondary, remote.URL, "remote-secret")
	if err != nil {
		t.Fatal(err)
	}
	if node.Local || node.ID == "local" {
		t.Fatal("invalid remote node")
	}
	probes := reg.ProbeAll(context.Background())
	if len(probes) != 2 || probes[0].State != "healthy" || probes[1].State != "healthy" {
		t.Fatalf("unexpected probes: %+v", probes)
	}
	compared, err := reg.Compare(context.Background(), "example.com.")
	if err != nil {
		t.Fatal(err)
	}
	if len(compared) != 2 || !compared[0].MatchesPrimary || compared[1].MatchesPrimary || compared[1].Serial != "24" {
		t.Fatalf("unexpected zone comparison: %+v", compared)
	}
	if err := reg.SetRole(node.ID, RolePrimary); err == nil {
		t.Fatal("multiple Primary labels allowed")
	}
	if err := reg.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if reg.Enabled() {
		t.Fatal("setting not disabled")
	}
	if _, err := os.Stat(filepath.Join(dir, "tokens", node.ID+".token")); err != nil {
		t.Fatalf("disabled mode should retain tokens: %v", err)
	}
	// Explicit saved UI setting overrides the environment's bootstrap default.
	reloaded, err := New(true, dir, local.URL, tokenPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Enabled() || len(reloaded.All()) != 1 {
		t.Fatalf("disabled mode should not load remote nodes: enabled=%v, nodes=%v", reloaded.Enabled(), reloaded.All())
	}
	if err := reloaded.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if len(reloaded.All()) != 2 {
		t.Fatalf("connections were not restored on re-enable: %+v", reloaded.All())
	}
	if err := reloaded.SetRole("local", RoleUnassigned); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.SetRole(node.ID, RolePrimary); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.Remove("local"); err == nil {
		t.Fatal("local node removal allowed")
	}
	if err := reloaded.Remove(node.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tokens", node.ID+".token")); !os.IsNotExist(err) {
		t.Fatalf("remote token retained after removing connection: %v", err)
	}
}

func TestRemoteURLValidation(t *testing.T) {
	rejected := []string{"http://192.0.2.8:9953", "https://user:pass@dns.example:9953", "https://dns.example/path", "file:///etc/passwd", "http://dns.example", "https://dns.example?secret=1"}
	for _, value := range rejected {
		if _, err := ValidateURL(value); err == nil {
			t.Fatalf("unsafe URL accepted: %s", value)
		}
	}
	for _, value := range []string{"http://127.0.0.1:9953", "http://[::1]:9953", "https://dns.example:9953"} {
		if _, err := ValidateURL(value); err != nil {
			t.Fatalf("valid URL rejected: %s: %v", value, err)
		}
	}
	if ValidateToken("token\r\n") == nil || ValidateToken("") == nil || ValidateName(" bad ") == nil || ValidateZone("foo/bar") == nil {
		t.Fatal("invalid values accepted")
	}
	if _, err := ValidateURL("https://" + strings.Repeat("a", 255) + ":9953"); err == nil {
		// There is no DNS lookup here; a syntactically long hostname may still parse.
		t.Log("long hostname URL validation is syntax-only")
	}
}

// A damaged optional nodes.json must not prevent default single-server startup.
func TestDisabledModeIgnoresInvalidOptionalRegistry(t *testing.T) {
	local := fakeEasyDNS(t, "local-secret", 25)
	defer local.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "control.token")
	if err := os.WriteFile(path, []byte("local-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nodes.json"), []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}
	reg, err := New(false, dir, local.URL, path, "")
	if err != nil {
		t.Fatalf("disabled panel was blocked by optional fleet registry: %v", err)
	}
	if len(reg.All()) != 1 {
		t.Fatalf("wanted local-only mode, got: %+v", reg.All())
	}
	if err := reg.SetEnabled(true); err == nil {
		t.Fatal("invalid registry unexpectedly enabled")
	}
	if reg.Enabled() {
		t.Fatal("enable failure must preserve disabled setting")
	}
}
