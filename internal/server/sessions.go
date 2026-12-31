package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxSessions = 1000

// sessionStore is the server-side list of valid panel sessions. A correctly
// signed cookie is accepted only while its entry exists, so signing out ends
// the session everywhere the cookie was copied to. Only SHA-256 digests are
// kept; the file cannot be used to rebuild a cookie.
type sessionStore struct {
	mu      sync.Mutex
	path    string // empty: memory only
	expires map[string]int64
}

func openSessions(stateDir string) (*sessionStore, error) {
	s := &sessionStore{expires: make(map[string]int64)}
	if stateDir == "" {
		return s, nil
	}
	s.path = filepath.Join(stateDir, "sessions.json")
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	// A damaged file means that everybody signs in again, never the opposite.
	if json.Unmarshal(raw, &s.expires) != nil || s.expires == nil {
		s.expires = make(map[string]int64)
	}
	return s, nil
}
func sessionDigest(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}
func (s *sessionStore) valid(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expires[sessionDigest(id)] > time.Now().Unix()
}
func (s *sessionStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	return len(s.expires)
}
func (s *sessionStore) add(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	for len(s.expires) >= maxSessions {
		oldest, at := "", int64(0)
		for k, v := range s.expires {
			if oldest == "" || v < at {
				oldest, at = k, v
			}
		}
		delete(s.expires, oldest)
	}
	s.expires[sessionDigest(id)] = time.Now().Add(sessionTTL).Unix()
	return s.save()
}
func (s *sessionStore) revoke(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.expires, sessionDigest(id))
	return s.save()
}
func (s *sessionStore) revokeAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expires = make(map[string]int64)
	return s.save()
}
func (s *sessionStore) sweep() {
	now := time.Now().Unix()
	for k, v := range s.expires {
		if v <= now {
			delete(s.expires, k)
		}
	}
}
func (s *sessionStore) save() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.Marshal(s.expires)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".sessions-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
