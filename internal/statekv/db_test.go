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

func TestSamplesStayInOrderAndAreReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.edkv")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	at := func(i int) time.Time { return now.Add(time.Duration(i) * time.Second) }
	for _, i := range []int{1, 2, 5, 3, 2, 9} {
		value := strings.Repeat("v", i)
		if i == 2 && len(db.series["m/n/"]) > 2 {
			value = "again"
		}
		if err := db.PutSample("n", at(i), []byte(value), now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.PutSample("n", at(4), []byte("old"), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.PutSample("n/x", at(4), nil, now); err == nil {
		t.Fatal("bad name accepted")
	}
	check := func() {
		t.Helper()
		got := ""
		if err := db.Samples("n", at(2), at(9), now, func(_ time.Time, b []byte) error { got += string(b) + " "; return nil }); err != nil || got != "again vvv vvvvv " {
			t.Fatalf("%q %v", got, err)
		}
		if e, err := db.Scan("m/n/", "", now, 0); err != nil || len(e) != 5 {
			t.Fatalf("%v %v", e, err)
		}
		if e, err := db.Latest("m/", now, 2); err != nil || len(e) != 2 || string(e[0].Value) != "vvvvvvvvv" || string(e[1].Value) != "vvvvv" {
			t.Fatalf("%v %v", e, err)
		}
	}
	check()
	if err := db.Compact(now); err != nil {
		t.Fatal(err)
	}
	check()
	if err := db.PutSample("n", at(10), []byte("x"), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, last, ok := db.SampleBounds("n", now); !ok || !last.Equal(at(10)) {
		t.Fatal(last, ok)
	}
}
