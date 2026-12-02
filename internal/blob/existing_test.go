package blob

import (
	"bytes"
	"os"
	"testing"
	"time"
)

// Regression: storing content the store already holds keeps the file in place, so a reader
// holding it open does not block the upload (Windows cannot rename over an open file),
// and refreshes its mtime, so gc treats it as freshly uploaded.
func TestPutExistingKeepsFileAndRefreshesMtime(t *testing.T) {
	s, err := New(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("same content")
	sha, _, err := s.Put(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(s.path(sha), old, old); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(s.path(sha))
	if err != nil {
		t.Fatal(err)
	}

	rc, _, err := s.Open(sha)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if _, _, err := s.Put(bytes.NewReader(data)); err != nil {
		t.Fatalf("Put of existing content while it is open: %v", err)
	}

	after, err := os.Stat(s.path(sha))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("existing blob was replaced, want it kept in place")
	}
	if !after.ModTime().After(old.Add(time.Hour)) {
		t.Fatalf("mtime = %v, want refreshed", after.ModTime())
	}
	if n := countFiles(t, s.dir); n != 1 {
		t.Fatalf("files = %d, want 1 (no temp file left)", n)
	}
}
