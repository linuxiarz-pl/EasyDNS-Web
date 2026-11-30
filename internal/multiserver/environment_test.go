package multiserver

import (
	"context"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvironmentTokensInMemoryAndRestoreAfterToggle(t *testing.T) {
	dir := t.TempDir()
	var remoteToken string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteToken = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"zones":[]}`)
	}))
	defer remote.Close()
	reg, err := NewConfigured(true, true, false, dir, "http://127.0.0.1:9953", "", "", "local-token")
	if err != nil {
		t.Fatal(err)
	}
	seeds := []config.ServerSeed{{Slot: 1, Name: "DNS Secondary", Role: RoleSecondary, URL: remote.URL, Token: "remote-env-token"}}
	if err = reg.ApplyEnvironment("DNS Primary", RolePrimary, seeds); err != nil {
		t.Fatal(err)
	}
	if got := reg.All(); len(got) != 2 || !got[1].Managed {
		t.Fatalf("configured nodes=%v", got)
	}
	nodes, err := os.ReadFile(filepath.Join(dir, "nodes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(nodes), "remote-env-token") || strings.Contains(string(nodes), "DNS Secondary") {
		t.Fatalf("env-defined node or secret persisted: %s", nodes)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "tokens", "*.token"))
	if len(files) != 0 {
		t.Fatalf("environment tokens persisted: %v", files)
	}
	node, client, _, found := reg.Get(reg.All()[1].ID)
	if !found || !node.Managed {
		t.Fatal("remote env node unavailable")
	}
	_, err = client.Get(context.Background(), "/api/v1/zones", nil)
	if err != nil {
		t.Fatal(err)
	}
	if remoteToken != "Bearer remote-env-token" {
		t.Fatalf("unexpected Authorization header %q", remoteToken)
	}
	if err = reg.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err = reg.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if len(reg.All()) != 2 {
		t.Fatalf("environment nodes lost on toggle: %v", reg.All())
	}
	if err = reg.Remove(reg.All()[1].ID); err == nil {
		t.Fatal("environment-managed server was removable from the UI")
	}
}

func TestTrustedHTTPRequiresExplicitOptIn(t *testing.T) {
	if _, err := ValidateURL("http://dns-primary:9953"); err == nil {
		t.Fatal("non-loopback HTTP accepted without opt-in")
	}
	if _, err := ValidateURLWithHTTP("http://dns-primary:9953", true); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateURL("https://dns-primary.example.net:9953"); err != nil {
		t.Fatal(err)
	}
}
