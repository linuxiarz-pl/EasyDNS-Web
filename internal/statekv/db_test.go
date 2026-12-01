package statekv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBinaryKVRestartCompactionAndExpiry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.edkv")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Put("m/local/00000001", []byte("old"), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Put("m/local/00000002", []byte("value"), now.Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Put("m/other/00000001", []byte("other"), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if yes, err := db.PutIfAbsent("m/local/00000002", []byte("wrong"), now.Add(time.Hour)); err != nil || yes {
		t.Fatalf("dedup=%t %v", yes, err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("database allowed two writers")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	entries, err := db.Scan("m/local/", "m/local/", now, 0)
	if err != nil || len(entries) != 1 || string(entries[0].Value) != "value" {
		t.Fatalf("restored entries: %+v %v", entries, err)
	}
	if err := db.Compact(now); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if stat.Mode().Perm() != 0600 {
		t.Fatalf("perms=%v", stat.Mode().Perm())
	}
	if _, err := db.PutIfAbsent("m/local/00000001", []byte("new"), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	entries, err = db.Scan("m/local/", "m/local/00000002", now, 0)
	if err != nil || len(entries) != 1 || string(entries[0].Value) != "value" {
		t.Fatalf("prefix scan %+v %v", entries, err)
	}
}
func TestTailRecoveryChecksumAndSymlinkSafety(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.edkv")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Put("a/local/hash/000001/abcd", []byte("event"), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte{0x0a, 0x01, 0x02})
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatalf("partial crash tail not recovered: %v", err)
	}
	entries, err := db.Scan("a/local/hash/", "a/local/hash/", time.Now(), 0)
	if err != nil || len(entries) != 1 {
		t.Fatalf("valid record lost: %+v %v", entries, err)
	}
	db.Close()
	f, err = os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	// The first complete frame is present after the 8-byte magic. Tamper with
	// its CRC and verify the database refuses to silently discard audit data.
	_, err = f.WriteAt([]byte{0, 0, 0, 0}, len64(magic)+4)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err = Open(path); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("CRC corruption accepted: %v", err)
	}
	link := filepath.Join(dir, "symlink.edkv")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(link); err == nil {
		t.Fatal("symlink accepted")
	}
}
func len64(s []byte) int64 { return int64(len(s)) }
