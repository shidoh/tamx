//go:build !windows

package blob

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Blob directories and files are owner-only whatever the process umask.
func TestOwnerOnlyModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := New(dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	sha, _, err := s.Put(bytes.NewReader([]byte("x")))
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{dir: 0o700, filepath.Dir(s.path(sha)): 0o700, s.path(sha): 0o600} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o, want %o", p, got, want)
		}
	}
}
