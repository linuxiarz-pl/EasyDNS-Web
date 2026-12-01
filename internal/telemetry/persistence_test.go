package telemetry

import (
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/statekv"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestMeasuredSeriesRestoresAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.edkv")
	db, err := statekv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().UTC().Truncate(time.Second).Add(-3 * time.Hour)
	h := New()
	if err := h.Attach(db, "local-abc", 30*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	mk := func(q uint64) easydns.Stats {
		return easydns.Stats{QueriesTotal: q, Responses: map[string]uint64{"noerror": q}, Sources: map[string]uint64{"authoritative": q}, Cache: easydns.Cache{Hits: q / 2, Misses: q / 2}}
	}
	h.Record(t0, mk(100))
	h.Record(t0.Add(15*time.Second), mk(130))
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = statekv.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	restored := New()
	if err := restored.Attach(db, "local-abc", 30*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	samples, _, last := restored.Snapshot()
	if len(samples) != 2 || !last.Equal(t0.Add(15*time.Second)) || samples[1].QueryRate == nil || math.Abs(*samples[1].QueryRate-2) > 0.01 {
		t.Fatalf("metrics lost after restart: %d %v %+v", len(samples), last, samples)
	}
	rows, err := restored.Since(t0.Add(-time.Second))
	if err != nil || len(rows) != 2 {
		t.Fatalf("long retention: %d %v", len(rows), err)
	}
	different := New()
	if err := different.Attach(db, "other-node", 30*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	rows, err = different.Since(t0.Add(-time.Second))
	if err != nil || len(rows) != 0 {
		t.Fatalf("cross-node leak: %+v %v", rows, err)
	}
	restored.Record(time.Now().UTC(), mk(9999))
	samples, _, _ = restored.Snapshot()
	if samples[len(samples)-1].QueryRate != nil {
		t.Fatal("restarted/reconnected counter gap interpreted as throughput")
	}
}
func TestParseLongMetricsWindows(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		span string
		want time.Duration
	}{{"7d", 7 * 24 * time.Hour}, {"30d", 30 * 24 * time.Hour}} {
		w := ParseWindow(tc.span, "auto", now)
		if w.Span != tc.want || w.Bucket < 5*time.Minute {
			t.Fatalf("long window=%+v", w)
		}
	}
	w := ParseWindow("30d", "15s", now)
	if w.Bucket < 15*time.Minute {
		t.Fatalf("unbounded chart points: %+v", w)
	}
}
