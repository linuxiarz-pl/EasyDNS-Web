package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestFingerprintedAssetsAreImmutableAndUnversionedPathsReject(t *testing.T) {
	css := assetURL("app.css")
	js := assetURL("app.js")
	icon := assetURL("icons.svg")
	pattern := regexp.MustCompile(`^/static/[a-z0-9.-]+\.[0-9a-f]{16}\.(css|js|svg)$`)
	for _, v := range []string{css, js, icon} {
		if !pattern.MatchString(v) {
			t.Fatalf("not a fingerprinted filename: %q", v)
		}
	}
	s := testPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"status":"ok"}`) }))
	r := httptest.NewRequest(http.MethodGet, "http://panel.test/login", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), css) || !strings.Contains(w.Body.String(), assetURL("vendor/bootstrap.min.css")) {
		t.Fatalf("login does not use fingerprinted CSS: %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "?rev=") || strings.Contains(w.Body.String(), "/static/app.css") {
		t.Fatal("old query-based cache busting remains")
	}
	for _, uri := range []string{css, js, icon} {
		w = httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://panel.test"+uri, nil))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatalf("asset %s status=%d cache=%q", uri, w.Code, w.Header().Get("Cache-Control"))
		}
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://panel.test/static/app.css", nil))
	if w.Code != 404 {
		t.Fatalf("unfingerprinted JS/CSS route was exposed: %d", w.Code)
	}
}
