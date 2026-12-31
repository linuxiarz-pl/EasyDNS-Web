package telemetry

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"math"
	"time"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/easydns"
)

// Counters in the order they are stored. New ones go at the end.
const (
	cQueries = iota
	cNoError
	cNXDomain
	cServFail
	cRefused
	cBlocked
	cRateLimited
	cCacheHits
	cCacheMisses
	cCacheEvictions
	cAuthoritative
	cRecursive
	cForward
	cCached
	cCacheEntries
	counters
)

// point is one poll of /stats as it is kept in memory and on disk. Rates are
// not stored: they follow from two neighbouring points.
type point struct {
	at            int64 // Unix time in nanoseconds
	c             [counters]uint64
	p50, p95, p99 float32 // milliseconds
}

const pointFormat = 1

func (p *point) time() time.Time { return time.Unix(0, p.at).UTC() }

func newPoint(t time.Time, s easydns.Stats) point {
	p := point{at: t.UnixNano(), p50: float32(s.LatencyP50S * 1000), p95: float32(s.LatencyP95S * 1000), p99: float32(s.LatencyP99S * 1000)}
	p.c = [counters]uint64{
		s.QueriesTotal, s.Responses["noerror"], s.Responses["nxdomain"], s.Responses["servfail"], s.Responses["refused"],
		s.Blocked, s.RateLimited, s.Cache.Hits, s.Cache.Misses, s.Cache.Evictions,
		s.Sources["authoritative"], s.Sources["recursive"], s.Sources["forward"], s.Sources["cache"], s.Cache.Entries,
	}
	return p
}

func (p *point) encode() []byte {
	b := make([]byte, 1, 96)
	b[0] = pointFormat
	for _, v := range p.c {
		b = binary.AppendUvarint(b, v)
	}
	for _, v := range [...]float32{p.p50, p.p95, p.p99} {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	return b
}

var errPoint = errors.New("damaged metric sample")

// decoder reads stored samples, also those written before 0.4.0. One decoder
// is used for a whole range, because the old format repeats a long description
// of its fields in each sample.
type decoder struct {
	head []byte
	in   bytes.Buffer
	gob  *gob.Decoder
}

func (d *decoder) decode(at time.Time, b []byte) (point, error) {
	p := point{at: at.UnixNano()}
	if len(b) == 0 {
		return p, errPoint
	}
	if b[0] != pointFormat {
		return p, d.old(&p, b)
	}
	b = b[1:]
	for i := range p.c {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return p, errPoint
		}
		p.c[i], b = v, b[n:]
	}
	if len(b) < 12 {
		return p, errPoint
	}
	for i, f := range [...]*float32{&p.p50, &p.p95, &p.p99} {
		*f = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return p, nil
}

// oldSample is the part of the gob format of panels before 0.4.0 that is needed.
type oldSample struct {
	QueriesTotal, NoError, NXDomain, ServFail, Refused, Blocked, RateLimited uint64
	CacheHits, CacheMisses, CacheEvictions                                   uint64
	Authoritative, Recursive, Forward, Cached                                uint64
	CacheEntries, P50MS, P95MS, P99MS                                        float64
}

func (d *decoder) old(p *point, b []byte) error {
	if d.gob != nil && bytes.HasPrefix(b, d.head) {
		b = b[len(d.head):]
	} else {
		n := gobTypes(b)
		if n < 0 {
			return errPoint
		}
		d.head = append([]byte(nil), b[:n]...)
		d.in.Reset()
		d.gob = gob.NewDecoder(&d.in)
	}
	d.in.Write(b)
	var s oldSample
	if err := d.gob.Decode(&s); err != nil {
		d.gob = nil
		return err
	}
	p.c = [counters]uint64{s.QueriesTotal, s.NoError, s.NXDomain, s.ServFail, s.Refused, s.Blocked, s.RateLimited,
		s.CacheHits, s.CacheMisses, s.CacheEvictions, s.Authoritative, s.Recursive, s.Forward, s.Cached, uint64(max(s.CacheEntries, 0))}
	p.p50, p.p95, p.p99 = float32(s.P50MS), float32(s.P95MS), float32(s.P99MS)
	return nil
}

// gobTypes returns the length of the type descriptions at the start of a gob
// stream: the messages whose type number is negative.
func gobTypes(b []byte) int {
	number := func(at int) (uint64, int) {
		if at >= len(b) {
			return 0, -1
		}
		if b[at] < 128 {
			return uint64(b[at]), at + 1
		}
		n := 256 - int(b[at])
		if n > 8 || at+1+n > len(b) {
			return 0, -1
		}
		v := uint64(0)
		for _, c := range b[at+1 : at+1+n] {
			v = v<<8 | uint64(c)
		}
		return v, at + 1 + n
	}
	for at := 0; ; {
		size, body := number(at)
		if body < 0 || size > uint64(len(b)-body) {
			return -1
		}
		id, next := number(body)
		if next < 0 {
			return -1
		}
		if id&1 == 0 { // gob keeps the sign in the lowest bit
			return at
		}
		at = body + int(size)
	}
}

// Recode turns a sample in the old format into the current one, and leaves
// anything it cannot read as it is.
func Recode() func([]byte) []byte {
	d := &decoder{}
	return func(b []byte) []byte {
		if len(b) == 0 || b[0] == pointFormat {
			return b
		}
		p, err := d.decode(time.Unix(0, 0), b)
		if err != nil {
			return b
		}
		return p.encode()
	}
}

// sample derives what the charts show. A rate is never averaged across a
// restart, poll outage or longer gap: missing intervals remain missing.
func (p *point) sample(prev *point) Sample {
	s := Sample{
		Time: p.time(), QueriesTotal: p.c[cQueries], NoError: p.c[cNoError], NXDomain: p.c[cNXDomain], ServFail: p.c[cServFail],
		Refused: p.c[cRefused], Blocked: p.c[cBlocked], RateLimited: p.c[cRateLimited], CacheHits: p.c[cCacheHits],
		CacheMisses: p.c[cCacheMisses], CacheEvictions: p.c[cCacheEvictions], Authoritative: p.c[cAuthoritative],
		Recursive: p.c[cRecursive], Forward: p.c[cForward], Cached: p.c[cCached],
		CacheEntries: float64(p.c[cCacheEntries]), P50MS: round(p.p50), P95MS: round(p.p95), P99MS: round(p.p99),
	}
	if prev == nil {
		return s
	}
	secs := time.Duration(p.at - prev.at).Seconds()
	if secs <= 0 || secs > maxGap.Seconds() {
		return s
	}
	values := new([cCacheEntries]float64) // one allocation for all rates
	for i, to := range [cCacheEntries]**float64{
		&s.QueryRate, &s.NoErrorRate, &s.NXDomainRate, &s.ServFailRate, &s.RefusedRate, &s.BlockedRate, &s.RateLimitedRate,
		&s.CacheHitsRate, &s.CacheMissesRate, &s.CacheEvictionsRate,
		&s.SourceAuthRate, &s.SourceRecursiveRate, &s.SourceForwardRate, &s.SourceCacheRate,
	} {
		if p.c[i] >= prev.c[i] {
			values[i] = float64(p.c[i]-prev.c[i]) / secs
			*to = &values[i]
		}
	}
	s.CacheHitRate = cachePercent(s.CacheHitsRate, s.CacheMissesRate)
	s.ErrorRate = errorPercent(s.QueryRate, s.ServFailRate, s.RefusedRate)
	return s
}

func round(v float32) float64 { return math.Round(float64(v)*1e4) / 1e4 }
