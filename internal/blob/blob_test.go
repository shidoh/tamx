package blob

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPutOpenRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 150*1024)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])

	sha, size, err := s.Put(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if sha != want || size != int64(len(data)) {
		t.Fatalf("got %s/%d, want %s/%d", sha, size, want, len(data))
	}
	if !s.Has(sha) {
		t.Fatal("Has = false after Put")
	}
	rc, osize, err := s.Open(sha)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, _ := io.ReadAll(rc)
	if !bytes.Equal(got, data) || osize != int64(len(data)) {
		t.Fatal("content or size mismatch")
	}

	if _, _, err := s.Put(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if n := countFiles(t, dir); n != 1 {
		t.Fatalf("files = %d, want 1", n)
	}
}

func TestMaxSizeBoundary(t *testing.T) {
	dir := t.TempDir()
	s, _ := New(dir, 10)
	if _, size, err := s.Put(bytes.NewReader(make([]byte, 10))); err != nil || size != 10 {
		t.Fatalf("exact max: size=%d err=%v", size, err)
	}
}

func TestTooLarge(t *testing.T) {
	dir := t.TempDir()
	s, _ := New(dir, 10)
	_, _, err := s.Put(bytes.NewReader(make([]byte, 11)))
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if n := countFiles(t, dir); n != 0 {
		t.Fatalf("files left = %d", n)
	}
}

func TestBadHash(t *testing.T) {
	s, _ := New(t.TempDir(), 10)
	if _, _, err := s.Open("../x"); !errors.Is(err, ErrBadHash) {
		t.Fatalf("Open err = %v", err)
	}
	if s.Has("../x") {
		t.Fatal("Has must be false for bad hash")
	}
}

func TestOpenMissing(t *testing.T) {
	s, _ := New(t.TempDir(), 10)
	_, _, err := s.Open(string(bytes.Repeat([]byte("a"), 64)))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want ErrNotExist", err)
	}
}

func TestListImportCheckWritable(t *testing.T) {
	src, _ := New(t.TempDir(), 1<<20)
	a, _, err := src.Put(bytes.NewReader([]byte("alpha")))
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := src.Put(bytes.NewReader([]byte("beta")))
	got, err := src.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !(got[0] == a || got[1] == a) || !(got[0] == b || got[1] == b) {
		t.Fatalf("List = %v", got)
	}
	if err := src.CheckWritable(); err != nil {
		t.Fatalf("CheckWritable: %v", err)
	}
	if again, _ := src.List(); len(again) != 2 {
		t.Fatalf("CheckWritable left files: %v", again)
	}

	dstDir := t.TempDir()
	dst, _ := New(dstDir, 1<<20)
	if err := dst.Import(a, bytes.NewReader([]byte("alpha"))); err != nil {
		t.Fatal(err)
	}
	if !dst.Has(a) {
		t.Fatal("imported blob missing")
	}
	if err := dst.Import(b, bytes.NewReader([]byte("corrupt"))); err == nil {
		t.Fatal("Import accepted content with a wrong hash")
	}
	if dst.Has(b) || countFiles(t, dstDir) != 1 {
		t.Fatal("failed Import left files behind")
	}
}
