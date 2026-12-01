package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestAuditReloadReportsZoneFailuresAndRestartRequired(t *testing.T) {
	calls := 0
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/config/reload":
			calls++
			fmt.Fprint(w, `{"zones":3,"restart_required":["tls","cache.persist"],"zone_errors":["example.test.: SOA serial not newer"]}`)
		case r.URL.Path == "/api/v1/status":
			fmt.Fprint(w, `{"version":"0.1.7"}`)
		case r.URL.Path == "/api/v1/policies":
			fmt.Fprint(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	sess := s.auth.makeSession()
	page := gapRequest(t, s, sess, http.MethodPost, "/configuration/reload", url.Values{"confirm": {"RELOAD"}})
	if calls != 1 {
		t.Fatalf("reload called %d times", calls)
	}
	if page.Code != http.StatusOK {
		t.Fatalf("warnings should be rendered without success redirect, got %d", page.Code)
	}
	text := page.Body.String()
	for _, want := range []string{"Reload needs attention", "example.test.: SOA serial not newer", "cache.persist", "tls", "previous snapshots", "full EasyDNS service restart"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing reload warning %q", want)
		}
	}
	if strings.Contains(text, "Configuration hot reload completed.") {
		t.Fatal("incorrect unqualified success")
	}
}

func TestAuditCleanReloadRedirects(t *testing.T) {
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"zones":3,"restart_required":[],"zone_errors":[]}`)
	}))
	sess := s.auth.makeSession()
	page := gapRequest(t, s, sess, http.MethodPost, "/configuration/reload", url.Values{"confirm": {"RELOAD"}})
	if page.Code != http.StatusSeeOther || page.Header().Get("Location") != "/configuration?notice=reloaded" {
		t.Fatalf("clean reload %d redirect=%q", page.Code, page.Header().Get("Location"))
	}
}
