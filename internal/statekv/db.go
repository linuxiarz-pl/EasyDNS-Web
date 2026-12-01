// Package statekv is a small, embedded, binary append-only key/value database.
// It provides CRC-protected records, fsync, a single-process file lock, expiring
// entries and atomic compaction. No SQL engine, server or runtime dependency is
// needed. This is panel-local state, never EasyDNS authoritative data.
package statekv

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

var magic = []byte("EDKV01\x00\n")
var crcTable = crc32.MakeTable(crc32.Castagnoli)

const maxFrame = 2 << 20 // prohibit unbounded allocations on corrupt input
const maxKey = 1024

type location struct {
	offset  int64
	size    int
	expires int64
}
type Entry struct {
	Key   string
	Value []byte
}
type DB struct {
	mu     sync.RWMutex
	f      *os.File
	lock   *os.File
	path   string
	index  map[string]location
	groups map[string][]string
	closed bool
}

// Open opens the exclusive single-writer panel database. A second panel using
// the same state directory fails instead of producing competing writes.
func Open(path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("state database path is empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(path); err == nil && (!fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0) {
		return nil, fmt.Errorf("state database is not a regular file: %s", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	lockPath := path + ".lock"
	if fi, err := os.Lstat(lockPath); err == nil && (!fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0) {
		return nil, fmt.Errorf("state lock is not a regular file: %s", lockPath)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("state already used by another process: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
		lock.Close()
		return nil, err
	}
	db := &DB{f: f, lock: lock, path: path, index: make(map[string]location), groups: make(map[string][]string)}
	if err := db.load(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Grouped timestamp keys make range scans proportional to a single node or
// zone's history, not to all samples from a fleet of DNS instances.
func groupKey(key string) string {
	parts := strings.Split(key, "/")
	if len(parts) >= 3 && parts[0] == "m" {
		return strings.Join(parts[:2], "/") + "/"
	}
	if len(parts) >= 4 && (parts[0] == "t" || parts[0] == "a") {
		return strings.Join(parts[:3], "/") + "/"
	}
	return ""
}
func (db *DB) addIndexKey(key string) {
	if _, exists := db.index[key]; exists {
		return
	}
	if group := groupKey(key); group != "" {
		db.groups[group] = append(db.groups[group], key)
	}
}

func (db *DB) load() error {
	size, err := db.f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if size == 0 {
		if _, err := db.f.WriteAt(magic, 0); err != nil {
			return err
		}
		if err := db.f.Sync(); err != nil {
			return err
		}
		size = int64(len(magic))
	}
	if size < int64(len(magic)) {
		return errors.New("state database truncated header")
	}
	head := make([]byte, len(magic))
	if _, err := db.f.ReadAt(head, 0); err != nil {
		return err
	}
	if string(head) != string(magic) {
		return errors.New("unsupported or corrupt state database format")
	}
	offset := int64(len(magic))
	for offset < size {
		var header [8]byte
		n, err := db.f.ReadAt(header[:], offset)
		if err == io.EOF && n < 8 {
			return db.trimTail(offset)
		}
		if err != nil {
			return err
		}
		length := int64(binary.LittleEndian.Uint32(header[:4]))
		if length < 12 || length > maxFrame {
			return fmt.Errorf("corrupt state frame at offset %d", offset)
		}
		if size-offset-8 < length {
			return db.trimTail(offset)
		}
		frame := make([]byte, length)
		if _, err := db.f.ReadAt(frame, offset+8); err != nil {
			return err
		}
		if crc32.Checksum(frame, crcTable) != binary.LittleEndian.Uint32(header[4:]) {
			return fmt.Errorf("state frame checksum failed at offset %d", offset)
		}
		expiry := int64(binary.LittleEndian.Uint64(frame[0:8]))
		keylen := int(binary.LittleEndian.Uint16(frame[8:10]))
		if keylen == 0 || keylen > maxKey || 11+keylen > len(frame) {
			return fmt.Errorf("invalid key at offset %d", offset)
		}
		op := frame[10]
		key := string(frame[11 : 11+keylen])
		if op == 0 {
			delete(db.index, key)
		} else if op == 1 {
			db.addIndexKey(key)
			db.index[key] = location{offset: offset + 8 + 11 + int64(keylen), size: len(frame) - 11 - keylen, expires: expiry}
		} else {
			return fmt.Errorf("unknown frame operation at offset %d", offset)
		}
		offset += 8 + length
	}
	_, err = db.f.Seek(0, io.SeekEnd)
	return err
}
func (db *DB) trimTail(offset int64) error {
	if err := db.f.Truncate(offset); err != nil {
		return err
	}
	if err := db.f.Sync(); err != nil {
		return err
	}
	_, err := db.f.Seek(0, io.SeekEnd)
	return err
}
func encode(key string, value []byte, expires int64, op byte) ([]byte, error) {
	if len(key) == 0 || len(key) > maxKey {
		return nil, errors.New("invalid state key length")
	}
	if strings.ContainsRune(key, '\x00') {
		return nil, errors.New("invalid state key")
	}
	size := 11 + len(key) + len(value)
	if size > maxFrame {
		return nil, errors.New("state value exceeds 2 MiB limit")
	}
	output := make([]byte, 8+size)
	binary.LittleEndian.PutUint32(output[:4], uint32(size))
	frame := output[8:]
	binary.LittleEndian.PutUint64(frame[:8], uint64(expires))
	binary.LittleEndian.PutUint16(frame[8:10], uint16(len(key)))
	frame[10] = op
	copy(frame[11:], key)
	copy(frame[11+len(key):], value)
	binary.LittleEndian.PutUint32(output[4:8], crc32.Checksum(frame, crcTable))
	return output, nil
}
func (db *DB) putLocked(key string, value []byte, expires time.Time, ifAbsent bool) (bool, error) {
	if db.closed {
		return false, errors.New("state database closed")
	}
	if ifAbsent {
		if loc, ok := db.index[key]; ok && (loc.expires == 0 || loc.expires > time.Now().UnixNano()) {
			return false, nil
		}
	}
	expiry := int64(0)
	if !expires.IsZero() {
		expiry = expires.UnixNano()
	}
	record, err := encode(key, value, expiry, 1)
	if err != nil {
		return false, err
	}
	pos, err := db.f.Seek(0, io.SeekEnd)
	if err != nil {
		return false, err
	}
	if _, err = db.f.Write(record); err != nil {
		return false, err
	}
	if err = db.f.Sync(); err != nil {
		return false, err
	}
	db.addIndexKey(key)
	db.index[key] = location{offset: pos + int64(8+11+len(key)), size: len(value), expires: expiry}
	return true, nil
}
func (db *DB) Put(key string, value []byte, expires time.Time) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	_, err := db.putLocked(key, value, expires, false)
	return err
}
func (db *DB) PutIfAbsent(key string, value []byte, expires time.Time) (bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.putLocked(key, value, expires, true)
}
func (db *DB) Scan(prefix, from string, now time.Time, limit int) ([]Entry, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.closed {
		return nil, errors.New("state database closed")
	}
	keys := make([]string, 0)
	if grouped, ok := db.groups[prefix]; ok {
		for _, key := range grouped {
			loc, exists := db.index[key]
			if exists && key >= from && (loc.expires == 0 || loc.expires > now.UnixNano()) {
				keys = append(keys, key)
			}
		}
	} else if groupKey(prefix) == prefix { // requested group is empty
		return []Entry{}, nil
	} else {
		for key, loc := range db.index {
			if strings.HasPrefix(key, prefix) && key >= from && (loc.expires == 0 || loc.expires > now.UnixNano()) {
				keys = append(keys, key)
			}
		}
	}
	sort.Strings(keys)
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	entries := make([]Entry, 0, len(keys))
	for _, key := range keys {
		loc := db.index[key]
		b := make([]byte, loc.size)
		if _, err := db.f.ReadAt(b, loc.offset); err != nil {
			return nil, err
		}
		entries = append(entries, Entry{Key: key, Value: b})
	}
	return entries, nil
}

// Compact drops expired values and rewrites the rest atomically. The separate
// lockfile remains locked across rename and prevents opening another writer.
func (db *DB) Compact(now time.Time) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return errors.New("state database closed")
	}
	tmp := db.path + ".tmp"
	if fi, err := os.Lstat(tmp); err == nil && (!fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0) {
		return errors.New("invalid temporary database path")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	cleanup := func(e error) error { f.Close(); os.Remove(tmp); return e }
	if _, err = f.Write(magic); err != nil {
		return cleanup(err)
	}
	keys := make([]string, 0, len(db.index))
	for key, loc := range db.index {
		if loc.expires == 0 || loc.expires > now.UnixNano() {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	next := make(map[string]location, len(keys))
	for _, key := range keys {
		loc := db.index[key]
		value := make([]byte, loc.size)
		if _, err := db.f.ReadAt(value, loc.offset); err != nil {
			return cleanup(err)
		}
		record, err := encode(key, value, loc.expires, 1)
		if err != nil {
			return cleanup(err)
		}
		pos, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			return cleanup(err)
		}
		if _, err = f.Write(record); err != nil {
			return cleanup(err)
		}
		next[key] = location{offset: pos + int64(8+11+len(key)), size: len(value), expires: loc.expires}
	}
	if err := f.Sync(); err != nil {
		return cleanup(err)
	}
	if err := os.Rename(tmp, db.path); err != nil {
		return cleanup(err)
	}
	dir, err := os.Open(filepath.Dir(db.path))
	if err == nil {
		_ = dir.Sync()
		dir.Close()
	}
	db.f.Close()
	db.f = f
	db.index = make(map[string]location, len(next))
	db.groups = make(map[string][]string)
	for key, loc := range next {
		db.addIndexKey(key)
		db.index[key] = loc
	}
	_, err = db.f.Seek(0, io.SeekEnd)
	return err
}
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return nil
	}
	db.closed = true
	err := db.f.Close()
	if db.lock != nil {
		_ = syscall.Flock(int(db.lock.Fd()), syscall.LOCK_UN)
		db.lock.Close()
	}
	return err
}
