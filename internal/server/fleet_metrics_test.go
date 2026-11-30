package server

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

func TestFleetModesUseAllServerStatsAndSelectedSingleMode(t *testing.T) {
	newBackend := func(queries, hits, misses, blocked uint64) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/api/v1/stats" {
				fmt.Fprintf(w, `{"queries_total":%d,"cache":{"hits":%d,"misses":%d},"cache_hit_rate":0.5,"blocked":%d,"rate_limited":3,"responses":{"noerror":%d},"sources":{"recursive":%d},"latency_p95_s":0.012}`, queries, hits, misses, blocked, queries, queries)
				return
			}
			fmt.Fprint(w, `{}`)
		}))
	}
	local := newBackend(100, 90, 10, 2)
	defer local.Close()
	remote := newBackend(300, 10, 90, 5)
	defer remote.Close()
	s := panelWithNodes(t, local.URL, t.TempDir())
	w := panelRequest(t, s, "GET", "/metrics?mode=aggregate", nil, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "METRICS SCOPE") || !strings.Contains(w.Body.String(), `data-metrics-mode="single"`) {
		t.Fatalf("multi-server disabled must remain single-node: %d", w.Code)
	}
	if err := s.nodes.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	node, err := s.nodes.Add("secondary-east", "secondary", remote.URL, "secret-remote")
	if err != nil {
		t.Fatal(err)
	}

	w = panelRequest(t, s, "GET", "/metrics?mode=aggregate", nil, nil)
	if w.Code != 200 {
		t.Fatalf("aggregate: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{`data-metrics-mode="aggregate"`, "2 / 2 responding", "400", "50.0%", "Per server", "Aggregate", "Split", "Single", "All configured servers"} {
		if !strings.Contains(body, want) {
			t.Errorf("aggregate missing %q", want)
		}
	}
	if strings.Contains(body, "secret-remote") || strings.Contains(body, "Switch</button>") {
		t.Fatal("auth token or redundant Switch button in HTML")
	}
	w = panelRequest(t, s, "GET", "/metrics?mode=split", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-metrics-mode="split"`) || !strings.Contains(w.Body.String(), "secondary-east") || !strings.Contains(w.Body.String(), "NOERROR by server") {
		t.Fatalf("split page missing server breakdown: %d", w.Code)
	}

	// Switch active server, then choose Single: only selected remote counters appear.
	w = panelRequest(t, s, "POST", "/servers/select", url.Values{"server_id": {node.ID}, "next": {"/metrics"}}, nil)
	var active *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == activeNodeCookie {
			active = c
		}
	}
	if active == nil {
		t.Fatal("node selection cookie missing")
	}
	w = panelRequest(t, s, "GET", "/metrics?mode=single", nil, active)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-metrics-mode="single"`) || !strings.Contains(w.Body.String(), "300") || strings.Contains(w.Body.String(), "2 / 2 responding") {
		t.Fatalf("single mode not scoped to remote: %d", w.Code)
	}

	// Query parameter preference should survive a refresh through an HTTP-only cookie.
	w = panelRequest(t, s, "GET", "/metrics?mode=split", nil, nil)
	var pref *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == metricsModeCookie {
			pref = c
		}
	}
	if pref == nil || !pref.HttpOnly || pref.Value != "split" {
		t.Fatal("fleet preference cookie missing or insecure")
	}
	w = panelRequest(t, s, "GET", "/metrics", nil, pref)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-metrics-mode="split"`) {
		t.Fatal("mode preference not restored")
	}
}

func TestFleetTelemetryAggregatesAndSplitWithoutSecrets(t *testing.T) {
	stub := func(q uint64) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) }))
	}
	local := stub(10)
	defer local.Close()
	remote := stub(20)
	defer remote.Close()
	s := panelWithNodes(t, local.URL, t.TempDir())
	if err := s.nodes.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	node, err := s.nodes.Add("remote-node", "secondary", remote.URL, "private-remote-token")
	if err != nil {
		t.Fatal(err)
	}
	_, _, hLocal := s.nodes.Default()
	_, _, hRemote, _ := s.nodes.Get(node.ID)
	t0 := time.Now().UTC().Truncate(15 * time.Second).Add(time.Second)
	mk := func(q, h, m uint64) easydns.Stats {
		return easydns.Stats{QueriesTotal: q, Responses: map[string]uint64{"noerror": q}, Cache: easydns.Cache{Hits: h, Misses: m}}
	}
	hLocal.Record(t0, mk(100, 10, 10))
	hLocal.Record(t0.Add(15*time.Second), mk(130, 30, 10))
	hRemote.Record(t0.Add(2*time.Second), mk(200, 0, 0))
	hRemote.Record(t0.Add(17*time.Second), mk(260, 0, 60))

	w := panelRequest(t, s, "GET", "/ui/telemetry?mode=aggregate", nil, nil)
	if w.Code != 200 {
		t.Fatalf("aggregate endpoint %d", w.Code)
	}
	var agg struct {
		Mode  string `json:"mode"`
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
		Samples []struct {
			Rate         *float64 `json:"queryRate"`
			Cache        *float64 `json:"cacheHitRate"`
			Contributors int      `json:"contributors"`
		} `json:"samples"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &agg); err != nil {
		t.Fatal(err)
	}
	if agg.Mode != "aggregate" || len(agg.Nodes) != 2 || len(agg.Samples) == 0 {
		t.Fatalf("aggregate shape: %+v", agg)
	}
	last := agg.Samples[len(agg.Samples)-1]
	if last.Rate == nil || math.Abs(*last.Rate-6) > 0.00001 || last.Cache == nil || math.Abs(*last.Cache-25) > 0.00001 || last.Contributors != 2 {
		t.Fatalf("bad weighted fleet aggregation: rate=%.8f cache=%.8f contributors=%d", *last.Rate, *last.Cache, last.Contributors)
	}
	if strings.Contains(w.Body.String(), "private-remote-token") {
		t.Fatal("token leaked to metrics JSON")
	}

	w = panelRequest(t, s, "GET", "/ui/telemetry?mode=split", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"mode":"split"`) || !strings.Contains(w.Body.String(), "remote-node") {
		t.Fatalf("split telemetry missing: %d", w.Code)
	}
	w = panelRequest(t, s, "GET", "/ui/telemetry", nil, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "remote-node") || !strings.Contains(w.Body.String(), `"samples"`) {
		t.Fatal("single telemetry was not preserved")
	}
}
