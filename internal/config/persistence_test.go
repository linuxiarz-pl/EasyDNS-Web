package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPersistentHistoryRetentionConfig(t *testing.T) {
	t.Setenv("EASYDNS_UI_PASSWORD", "a-sufficiently-long-admin-password")
	t.Setenv("EASYDNS_UI_SESSION_AUTO", "true")
	t.Setenv("EASYDNS_UI_SESSION_KEY_FILE", filepath.Join(t.TempDir(), "session.key"))
	t.Setenv("EASYDNS_UI_RETENTION_DAYS", "")
	conf := filepath.Join(t.TempDir(), "history.toml")
	if err := os.WriteFile(conf, []byte("[panel]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EASYDNS_UI_CONFIG_FILE", conf)
	cfg, err := Load()
	if err != nil || cfg.RetentionDays != 30 {
		t.Fatalf("default retention: %+v %v", cfg.RetentionDays, err)
	}
	if err = os.WriteFile(conf, []byte("[panel]\nretention_days = 7\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EASYDNS_UI_CONFIG_FILE", conf)
	cfg, err = Load()
	if err != nil || cfg.RetentionDays != 7 {
		t.Fatalf("TOML retention: %d %v", cfg.RetentionDays, err)
	}
	t.Setenv("EASYDNS_UI_RETENTION_DAYS", "45")
	cfg, err = Load()
	if err != nil || cfg.RetentionDays != 45 {
		t.Fatalf("environment override: %d %v", cfg.RetentionDays, err)
	}
	for _, bad := range []string{"-1", "0", "366", "invalid"} {
		t.Setenv("EASYDNS_UI_RETENTION_DAYS", bad)
		if _, err := Load(); err == nil {
			t.Fatalf("invalid retention %q accepted", bad)
		}
	}
}
