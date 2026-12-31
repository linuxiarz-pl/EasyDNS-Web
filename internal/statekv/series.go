package statekv

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Measured samples ("m/<server>/<20-digit nanoseconds>") are by far the most
// numerous entries: 172800 for each server in 30 days. A map with their text
// keys costs hundreds of bytes for each, so they are kept as sorted arrays.
type point struct {
	at, offset, expires int64
	size                int32
}

func (p point) live(now time.Time) bool { return p.expires == 0 || p.expires > now.UnixNano() }

const stampDigits = 20

// seriesKey splits a sample key into its series ("m/<server>/") and time.
func seriesKey[T string | []byte](key T) (series T, at int64, ok bool) {
	cut := len(key) - stampDigits
	if cut < 4 || key[0] != 'm' || key[1] != '/' || key[cut-1] != '/' {
		return series, 0, false
	}
	for i := 2; i < cut-1; i++ {
		if key[i] == '/' {
			return series, 0, false
		}
	}
	for i := cut; i < len(key); i++ {
		d := key[i]
		if d < '0' || d > '9' || at > (1<<63-1-9)/10 {
			return series, 0, false
		}
		at = at*10 + int64(d-'0')
	}
	return key[:cut], at, true
}

func (db *DB) setPoint(name string, p point) {
	s := db.series[name]
	if n := len(s); n == 0 || s[n-1].at < p.at {
		db.series[name] = append(s, p)
		return
	}
	i := sort.Search(len(s), func(i int) bool { return s[i].at >= p.at })
	if s[i].at == p.at {
		s[i] = p
		return
	}
	s = append(s, point{})
	copy(s[i+1:], s[i:])
	s[i] = p
	db.series[name] = s
}

func (db *DB) dropPoint(name string, at int64) {
	s := db.series[name]
	if i := sort.Search(len(s), func(i int) bool { return s[i].at >= at }); i < len(s) && s[i].at == at {
		db.series[name] = append(s[:i], s[i+1:]...)
	}
}

func (db *DB) findPoint(name string, at int64) (point, bool) {
	s := db.series[name]
	i := sort.Search(len(s), func(i int) bool { return s[i].at >= at })
	if i < len(s) && s[i].at == at {
		return s[i], true
	}
	return point{}, false
}

// reader reads values that mostly lie one after another in the file without
// asking the system for each of them.
type reader struct {
	f     *os.File
	buf   []byte
	start int64
	n     int
}

// value is valid until the next call.
func (r *reader) value(offset int64, size int) ([]byte, error) {
	if size > cap(r.buf) {
		r.buf = make([]byte, max(size, 64<<10))
		r.n = 0
	}
	r.buf = r.buf[:cap(r.buf)]
	if offset < r.start || offset+int64(size) > r.start+int64(r.n) {
		n, err := r.f.ReadAt(r.buf, offset)
		if n < size {
			if err == nil {
				err = errors.New("short read")
			}
			return nil, err
		}
		r.start, r.n = offset, n
	}
	i := int(offset - r.start)
	return r.buf[i : i+size : i+size], nil
}

// Samples calls fn for each stored sample of a server in [from, to), oldest
// first. The value is valid only during the call.
func (db *DB) Samples(server string, from, to, now time.Time, fn func(at time.Time, value []byte) error) error {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.closed {
		return errors.New("state database closed")
	}
	s := db.series["m/"+server+"/"]
	lo, hi := from.UnixNano(), to.UnixNano()
	r := reader{f: db.f}
	for i := sort.Search(len(s), func(i int) bool { return s[i].at >= lo }); i < len(s) && s[i].at < hi; i++ {
		if !s[i].live(now) {
			continue
		}
		b, err := r.value(s[i].offset, int(s[i].size))
		if err != nil {
			return err
		}
		if err := fn(time.Unix(0, s[i].at).UTC(), b); err != nil {
			return err
		}
	}
	return nil
}

// PutSample stores one sample of a server.
func (db *DB) PutSample(server string, at time.Time, value []byte, expires time.Time) error {
	if server == "" || strings.ContainsAny(server, "/\x00") || at.UnixNano() <= 0 {
		return errors.New("invalid sample key")
	}
	return db.Put(fmt.Sprintf("m/%s/%0*d", server, stampDigits, at.UnixNano()), value, expires)
}

// SampleBounds returns the times of the oldest and newest stored sample.
func (db *DB) SampleBounds(server string, now time.Time) (first, last time.Time, ok bool) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	s := db.series["m/"+server+"/"]
	for i := range s {
		if s[i].live(now) {
			return time.Unix(0, s[i].at).UTC(), time.Unix(0, s[len(s)-1].at).UTC(), true
		}
	}
	return
}

func (p point) key(series string) string {
	d := strconv.FormatInt(p.at, 10)
	return series + strings.Repeat("0", stampDigits-len(d)) + d
}
