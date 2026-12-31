package telemetry

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"math/rand"
	"path/filepath"
	"testing"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/statekv"
)

func testStats(q uint64) easydns.Stats {
	return easydns.Stats{QueriesTotal: q, Blocked: q / 50, RateLimited: q / 90, LatencyP95S: float64(q%7) / 1000,
		Responses: map[string]uint64{"noerror": q * 8 / 10, "nxdomain": q / 10, "servfail": q / 100, "refused": q / 70},
		Sources:   map[string]uint64{"authoritative": q / 2, "recursive": q / 3},
		Cache:     easydns.Cache{Hits: q / 2, Misses: q / 3, Entries: q % 1000}}
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if !bytes.Equal(a, b) {
		t.Fatalf("%s differs:\n%.600s\n%.600s", what, a, b)
	}
}

// Reading a range day by day must give the same charts as reading it at once.
func TestChartsFromDaysEqualChartsFromEverything(t *testing.T) {
	db, err := statekv.Open(filepath.Join(t.TempDir(), "h.edkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	r := rand.New(rand.NewSource(4))
	var hs []*History
	for n, id := range []string{"one", "two"} {
		h := New()
		if err := h.Attach(db, id, 30*24*time.Hour); err != nil {
			t.Fatal(err)
		}
		q := uint64(1000)
		for at := now.Add(-60 * time.Hour).Add(time.Duration(n) * 4 * time.Second); at.Before(now); at = at.Add(15 * time.Second) {
			q += uint64(r.Intn(400))
			switch r.Intn(900) {
			case 0:
				q = 5 // restart
			case 1:
				at = at.Add(time.Duration(r.Intn(90)) * time.Minute)
			}
			h.Record(at, testStats(q))
		}
		hs = append(hs, h)
	}
	for _, w := range []Window{ParseWindow("7d", "5m", now), ParseWindow("7d", "1h", now), ParseWindow("24h", "auto", now), ParseWindow("1h", "15s", now), ParseWindow("30d", "auto", now)} {
		nodes := []FleetNode{{ID: "one"}, {ID: "two"}}
		sum := FleetWindow(nodes, hs, w, true)
		var all []FleetNode
		for i, h := range hs {
			full, err := h.Since(w.From.Add(-time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			want := WindowSamples(full, w)
			got, err := h.Window(w)
			if err != nil {
				t.Fatal(err)
			}
			if len(want) < 10 {
				t.Fatalf("%s: only %d points", w.Range, len(want))
			}
			same(t, w.Range+" window", got, want)
			same(t, w.Range+" fleet node", nodes[i].Samples, want)
			all = append(all, FleetNode{Samples: full})
		}
		same(t, w.Range+" sum", sum, WindowFleet(AggregateFleet(all), w))
	}
}

func TestSamplesOfOlderPanelsAreReadAndRewritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.edkv")
	db, err := statekv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Add(-50 * time.Hour)
	var want []Sample
	var prev *point
	for i := range 3000 {
		p := newPoint(start.Add(time.Duration(i)*15*time.Second), testStats(uint64(i*i)))
		s := p.sample(prev)
		prev = &p
		want = append(want, s)
		var b bytes.Buffer
		if err := gob.NewEncoder(&b).Encode(s); err != nil {
			t.Fatal(err)
		}
		if err := db.PutSample("n", s.Time, b.Bytes(), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string) {
		h := New()
		if err := h.Attach(db, "n", time.Hour); err != nil {
			t.Fatal(err)
		}
		got, err := h.Since(start.Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		same(t, what, got, want)
	}
	check("old format")
	db.Rewrite = Recode()
	if err := db.Compact(time.Now()); err != nil {
		t.Fatal(err)
	}
	check("rewritten")
	db.Close()
	if db, err = statekv.Open(path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check("reopened")
	if err := db.PutSample("n", start.Add(-time.Second), []byte{pointFormat, 1}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := New().Attach(db, "n", time.Hour); err != nil {
		t.Fatal(err) // outside the last day
	}
	h := New()
	_ = h.Attach(db, "n", time.Hour)
	if _, err := h.Since(start.Add(-time.Hour)); err == nil {
		t.Fatal("a damaged sample was accepted")
	}
}

func TestMemoryKeepsOneDay(t *testing.T) {
	h := New()
	t0 := time.Now().UTC().Add(-48 * time.Hour)
	for i := range 2 * maxSamples {
		h.Record(t0.Add(time.Duration(i)*15*time.Second), testStats(uint64(i)))
	}
	s, _, _ := h.Snapshot()
	last, n, _, _ := h.Status()
	if len(s) != maxSamples || n != maxSamples || s[0].QueryRate == nil || !last.Time.Equal(s[len(s)-1].Time) || cap(h.points) > 2*maxSamples {
		t.Fatalf("%d %d %d", len(s), n, cap(h.points))
	}
}
