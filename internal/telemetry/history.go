// Package telemetry derives time series from genuine EasyDNS REST counter polls.
// This is panel memory, not Prometheus or an invented DNS history endpoint.
package telemetry

import (
	"context"
	"fmt"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/statekv"
	"sort"
	"strings"
	"sync"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

const PollInterval = 15 * time.Second
const MaxHistory = 24 * time.Hour
const maxSamples = int(MaxHistory/PollInterval) + 1

type Sample struct {
	Time           time.Time `json:"time"`
	QueriesTotal   uint64    `json:"-"`
	NoError        uint64    `json:"-"`
	NXDomain       uint64    `json:"-"`
	ServFail       uint64    `json:"-"`
	Refused        uint64    `json:"-"`
	Blocked        uint64    `json:"-"`
	RateLimited    uint64    `json:"-"`
	CacheHits      uint64    `json:"-"`
	CacheMisses    uint64    `json:"-"`
	CacheEvictions uint64    `json:"-"`
	Authoritative  uint64    `json:"-"`
	Recursive      uint64    `json:"-"`
	Forward        uint64    `json:"-"`
	Cached         uint64    `json:"-"`

	QueryRate           *float64 `json:"queryRate"`
	NoErrorRate         *float64 `json:"noerror"`
	NXDomainRate        *float64 `json:"nxdomain"`
	ServFailRate        *float64 `json:"servfail"`
	RefusedRate         *float64 `json:"refused"`
	BlockedRate         *float64 `json:"blocked"`
	RateLimitedRate     *float64 `json:"rateLimitedRate"`
	SourceAuthRate      *float64 `json:"authoritativeRate"`
	SourceRecursiveRate *float64 `json:"recursiveRate"`
	SourceForwardRate   *float64 `json:"forwardRate"`
	SourceCacheRate     *float64 `json:"cacheSourceRate"`
	CacheHitsRate       *float64 `json:"cacheHitsRate"`
	CacheMissesRate     *float64 `json:"cacheMissesRate"`
	CacheEvictionsRate  *float64 `json:"cacheEvictionsRate"`
	CacheHitRate        *float64 `json:"cacheHitRate"`
	ErrorRate           *float64 `json:"errorRate"`
	CacheEntries        float64  `json:"cacheEntries"`
	P50MS               float64  `json:"p50ms"`
	P95MS               float64  `json:"p95ms"`
	P99MS               float64  `json:"p99ms"`
}

type History struct {
	mu        sync.RWMutex
	points    []point // the last MaxHistory
	lastErr   string
	lastPoll  time.Time
	db        *statekv.DB
	nodeID    string
	retention time.Duration
}

// maxGap is the longest time between two polls that still gives a rate.
const maxGap = PollInterval * 5 / 2

func New() *History { return &History{} }

// Attach restores recent in-memory samples and connects durable sampling for a
// stable node ID. Older retained samples remain on disk for long chart ranges.
func (h *History) Attach(db *statekv.DB, id string, retention time.Duration) error {
	if db == nil || id == "" || strings.ContainsAny(id, "/\x00") || retention <= 0 {
		return fmt.Errorf("invalid persistent telemetry parameters")
	}
	now := time.Now()
	points, err := stored(db, id, now.Add(-MaxHistory), forever)
	if err != nil {
		return err
	}
	if len(points) > maxSamples {
		points = points[len(points)-maxSamples:]
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.db, h.nodeID, h.retention = db, id, retention
	h.points = points
	if len(points) > 0 {
		h.lastPoll = points[len(points)-1].time()
	}
	return nil
}

var forever = time.Unix(0, 1<<62)

func stored(db *statekv.DB, id string, from, to time.Time) ([]point, error) {
	var points []point
	var d decoder
	err := db.Samples(id, from, to, time.Now(), func(at time.Time, b []byte) error {
		p, err := d.decode(at, b)
		if err != nil {
			return fmt.Errorf("decode metric sample: %w", err)
		}
		points = append(points, p)
		return nil
	})
	return points, err
}

// between returns the samples in [from, to), from memory if it has them all.
func (h *History) between(from, to time.Time) ([]Sample, error) {
	// the first sample needs the one before it to have rates
	lead := from.Add(-maxGap)
	h.mu.RLock()
	db, id := h.db, h.nodeID
	var points []point
	if db == nil || len(h.points) > 0 && h.points[0].at <= lead.UnixNano() {
		first := sort.Search(len(h.points), func(i int) bool { return h.points[i].at >= lead.UnixNano() })
		end := sort.Search(len(h.points), func(i int) bool { return h.points[i].at >= to.UnixNano() })
		points = append(points, h.points[first:max(first, end)]...)
		db = nil
	}
	h.mu.RUnlock()
	if db != nil {
		var err error
		if points, err = stored(db, id, lead, to); err != nil {
			return nil, err
		}
	}
	out := make([]Sample, 0, len(points))
	for i := range points {
		if points[i].at < from.UnixNano() {
			continue
		}
		var prev *point
		if i > 0 {
			prev = &points[i-1]
		}
		out = append(out, points[i].sample(prev))
	}
	return out, nil
}

// bounds returns the times of the first and last known sample.
func (h *History) bounds() (first, last time.Time, ok bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.db != nil {
		if first, last, ok = h.db.SampleBounds(h.nodeID, time.Now()); ok {
			return
		}
	}
	if len(h.points) == 0 {
		return
	}
	return h.points[0].time(), h.points[len(h.points)-1].time(), true
}

// Since returns all samples from a time on.
func (h *History) Since(since time.Time) ([]Sample, error) { return h.between(since, forever) }
func cachePercent(hits, misses *float64) *float64 {
	if hits == nil || misses == nil || *hits+*misses <= 0 {
		return nil
	}
	v := 100 * *hits / (*hits + *misses)
	return &v
}
func errorPercent(total, servfail, refused *float64) *float64 {
	if total == nil || servfail == nil || refused == nil || *total <= 0 {
		return nil
	}
	v := 100 * (*servfail + *refused) / *total
	return &v
}
func (h *History) Record(t time.Time, s easydns.Stats) {
	p := newPoint(t, s)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastErr = ""
	if h.db != nil {
		if err := h.db.PutSample(h.nodeID, t, p.encode(), t.Add(h.retention)); err != nil {
			h.lastErr = "Persistent metric write failed: " + err.Error()
		}
	}
	if len(h.points) >= maxSamples+maxSamples/8 {
		h.points = h.points[:copy(h.points, h.points[len(h.points)-maxSamples+1:])]
	}
	h.points = append(h.points, p)
	h.lastPoll = t
}
func (h *History) Failed(msg string) { h.mu.Lock(); defer h.mu.Unlock(); h.lastErr = msg }

// Snapshot returns the samples of the last day.
func (h *History) Snapshot() ([]Sample, string, time.Time) {
	from := time.Unix(0, 0)
	h.mu.RLock()
	if len(h.points) > maxSamples {
		from = h.points[len(h.points)-maxSamples].time()
	}
	points := h.points
	out := make([]Sample, 0, min(len(points), maxSamples))
	for i := range points {
		if points[i].at < from.UnixNano() {
			continue
		}
		var prev *point
		if i > 0 {
			prev = &points[i-1]
		}
		out = append(out, points[i].sample(prev))
	}
	defer h.mu.RUnlock()
	return out, h.lastErr, h.lastPoll
}

// Status is the newest sample, or nil, and how many the last day has.
func (h *History) Status() (last *Sample, count int, problem string, polled time.Time) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if n := len(h.points); n > 0 {
		var prev *point
		if n > 1 {
			prev = &h.points[n-2]
		}
		s := h.points[n-1].sample(prev)
		last = &s
	}
	return last, min(len(h.points), maxSamples), h.lastErr, h.lastPoll
}
func (h *History) Run(ctx context.Context, c *easydns.Client) {
	poll := func() {
		var stats easydns.Stats
		requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if _, err := c.Get(requestCtx, "/api/v1/stats", &stats); err != nil {
			h.Failed("API sampling unavailable")
			return
		}
		h.Record(time.Now().UTC(), stats)
	}
	poll()
	ticker := time.NewTicker(PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		}
	}
}
