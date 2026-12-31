package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func configForTest(t *testing.T, contents string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EASYDNS_UI_CONFIG_FILE", file)
	t.Setenv("EASYDNS_UI_SESSION_AUTO", "true")
	t.Setenv("EASYDNS_UI_SESSION_KEY_FILE", filepath.Join(t.TempDir(), "session.key"))
	return file
}

func TestDebianConfigTOMLLoadsSecretsAndTwoRemotes(t *testing.T) {
	configForTest(t, `# Server admin credentials and APIs
[panel]
listen = "127.0.0.1:18448"
username = "operator"
password = "long-secret#pass-word!"
cookie_secure = true
[api]
url = "https://primary.example.net:9953"
token = 'primary#token' # a literal string
[multiserver]
enabled = true
local_name = "Primary DNS"
local_role = "primary"
[[servers]]
slot = 1
name = "Secondary One"
role = "secondary"
url = "https://secondary-1.example.net:9953"
token = "remote#one" # not a comment in token
[[servers]]
slot = 2
name = "Secondary Two"
url = "https://secondary-2.example.net:9953"
token = "remote-two"
`)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:18448" || c.Username != "operator" || c.Password != "long-secret#pass-word!" || c.APIToken != "primary#token" || !c.MultiServer || !c.MultiServerExplicit || !c.LocalRoleExplicit || !c.CookieSecure {
		t.Fatal("TOML settings not applied")
	}
	if len(c.Servers) != 2 || c.Servers[0].Slot != 1 || c.Servers[0].Token != "remote#one" || c.Servers[1].Slot != 2 || c.Servers[1].Role != "secondary" {
		t.Fatalf("invalid TOML servers: %#v", c.Servers)
	}
}

func TestConfigEnvOverridesTOMLAndServerSlot(t *testing.T) {
	configForTest(t, `[panel]
password = "file-password-is-very-long"
username = "operator"
[api]
url = "https://source.example.org:9953"
token = "file-token"
[multiserver]
enabled = true
[[servers]]
slot = 2
name = "File Server"
role = "secondary"
url = "https://file.example.org:9953"
token = "file-remote-token"
`)
	t.Setenv("EASYDNS_UI_USERNAME", "env-admin")
	t.Setenv("EASYDNS_UI_PASSWORD", "env-password-is-long-and-strong")
	t.Setenv("EASYDNS_API_TOKEN", "env-token")
	t.Setenv("EASYDNS_UI_MULTISERVER", "false")
	t.Setenv("EASYDNS_UI_SERVER_2_NAME", "Env Server")
	t.Setenv("EASYDNS_UI_SERVER_2_URL", "https://env.example.org:9953")
	t.Setenv("EASYDNS_UI_SERVER_2_TOKEN", "env-remote-token")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Username != "env-admin" || c.Password != "env-password-is-long-and-strong" || c.APIToken != "env-token" || c.MultiServer || !c.MultiServerExplicit {
		t.Fatal("environment did not override TOML")
	}
	if len(c.Servers) != 1 || c.Servers[0].Name != "Env Server" || c.Servers[0].Token != "env-remote-token" {
		t.Fatalf("environment slot not replaced: %#v", c.Servers)
	}
}

func TestExampleConfigHasValidSyntax(t *testing.T) {
	path := "../../packaging/easydns-ui.toml"
	c := Config{}
	if err := readTOMLConfig(&c, path); err != nil {
		t.Fatalf("packaged sample invalid: %v", err)
	}
	if c.APIURL != "http://127.0.0.1:9953" || c.PasswordFile != "/etc/easydns-ui/panel.password" || c.MultiServer || len(c.Servers) != 0 {
		t.Fatal("packaged defaults changed")
	}
}

func TestConfigRejectsInvalidOrDuplicateKeysWithoutEchoingSecrets(t *testing.T) {
	tests := []string{
		`[panel]
password="secret-test-123456789"
passwrod="secret-test-123456789"
`,
		`[panel]
password="secret-test-123456789"
password="secret-test-123456789"
`,
		`[panel]
password = true
`,
		`[panel]
password="secret-test-123456789"
[[servers]]
slot=1
[[servers]]
slot=1
`,
		`[panel]
password="secret-test-123456789"
foo = [1,2]
`,
		`[panel]
password="secret-test-123456789"
` + "[wrong]\nvalue = true\n",
	}
	for i, test := range tests {
		p := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(p, []byte(test), 0600); err != nil {
			t.Fatal(err)
		}
		var c Config
		err := readTOMLConfig(&c, p)
		if err == nil || strings.Contains(err.Error(), "secret-test-123456789") {
			t.Fatalf("case %d error=%v", i, err)
		}
	}
}

func TestConfigExplicitMissingFileReturnsError(t *testing.T) {
	t.Setenv("EASYDNS_UI_CONFIG_FILE", filepath.Join(t.TempDir(), "missing.toml"))
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "missing.toml") {
		t.Fatal(err)
	}
}

func TestTrustedProxies(t *testing.T) {
	got, err := parseProxies("127.0.0.1, 10.1.2.3/8,::1")
	if err != nil || len(got) != 3 || got[0].String() != "127.0.0.1/32" || got[1].String() != "10.0.0.0/8" {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"proxy.local", "0.0.0.0/0", "::/0", "10.0.0.1/99"} {
		if _, err := parseProxies(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
