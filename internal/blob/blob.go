// Package blob stores attachments as content-addressed files on disk.
package blob

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	// dirPerm and filePerm keep attachments to the server's own user, as the database.
	dirPerm    = 0o700
	filePerm   = 0o600
	tempPrefix = ".put-"
)

var (
	// ErrTooLarge is returned when the input exceeds the store's size limit.
	ErrTooLarge = errors.New("blob: too large")
	// ErrBadHash is returned when a sha256 string is not 64 lowercase hex chars.
	ErrBadHash = errors.New("blob: bad hash")

	hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Store keeps blobs under <dir>/<aa>/<sha256>.
type Store struct {
	dir     string
	maxSize int64
}

// New creates the store directory if needed.
func New(dir string, maxSize int64) (*Store, error) {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("blob: create dir: %w", err)
	}
	return &Store{dir: dir, maxSize: maxSize}, nil
}

func (s *Store) path(sha string) string {
	return filepath.Join(s.dir, sha[:2], sha)
}

// Put reads r into the store and returns its sha256 and size.
func (s *Store) Put(r io.Reader) (sha string, size int64, err error) {
	return s.put(r, "")
}

// Import stores r under sha, refusing content whose sha256 differs. An existing blob is kept as is.
func (s *Store) Import(sha string, r io.Reader) error {
	if !hashRe.MatchString(sha) {
		return ErrBadHash
	}
	if s.Has(sha) {
		return nil
	}
	_, _, err := s.put(r, sha)
	return err
}

// put writes r through a temp file and renames it into place; a non-empty want must match the hash.
func (s *Store) put(r io.Reader, want string) (sha string, size int64, err error) {
	st, err := s.Stage(r)
	if err != nil {
		return "", 0, err
	}
	if want != "" && st.SHA256 != want {
		st.Discard()
		return "", 0, fmt.Errorf("blob: content of %s hashes to %s", want, st.SHA256)
	}
	if err := st.Commit(); err != nil {
		return "", 0, err
	}
	return st.SHA256, st.Size, nil
}

// Staged is content written to a temp file and hashed but not yet in the store. The caller
// must call exactly one of Commit and Discard.
type Staged struct {
	SHA256 string
	Size   int64
	store  *Store
	tmp    string
}

// Stage writes r to a temp file and hashes it, without making it visible in the store.
func (s *Store) Stage(r io.Reader) (*Staged, error) {
	tmp, err := os.CreateTemp(s.dir, tempPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("blob: temp file: %w", err)
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, s.maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("blob: write: %w", err)
	}
	if size > s.maxSize {
		return nil, ErrTooLarge
	}
	if err := tmp.Chmod(filePerm); err != nil {
		return nil, fmt.Errorf("blob: chmod: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return nil, fmt.Errorf("blob: fsync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("blob: close: %w", err)
	}
	done = true
	return &Staged{SHA256: hex.EncodeToString(h.Sum(nil)), Size: size, store: s, tmp: tmpName}, nil
}

// Discard removes the staged temp file; the store is unchanged.
func (st *Staged) Discard() { _ = os.Remove(st.tmp) }

// Commit moves the staged content into the store under its hash. Content the store already
// holds stays in place, with its mtime refreshed so gc sees a fresh upload: a reader may hold
// the file open, and Windows cannot rename over an open file.
func (st *Staged) Commit() error {
	dst := st.store.path(st.SHA256)
	if kept, err := refreshExisting(dst); err != nil || kept {
		st.Discard()
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		st.Discard()
		return fmt.Errorf("blob: create shard dir: %w", err)
	}
	if err := os.Rename(st.tmp, dst); err != nil {
		st.Discard()
		return fmt.Errorf("blob: rename: %w", err)
	}
	return syncDir(filepath.Dir(dst))
}

// refreshExisting touches the blob at dst and reports whether it exists; a blob gc removes
// meanwhile counts as missing, so the caller stores it again.
func refreshExisting(dst string) (bool, error) {
	now := time.Now()
	err := os.Chtimes(dst, now, now)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("blob: refresh existing: %w", err)
	}
	return true, nil
}

// syncDir makes a rename into dir durable: without it a crash can lose the new directory
// entry although the file data was synced. Windows cannot open a directory for syncing.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("blob: open shard dir: %w", err)
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return fmt.Errorf("blob: fsync shard dir: %w", err)
	}
	return d.Close()
}

// Open returns the blob content and its size.
func (s *Store) Open(sha string) (io.ReadCloser, int64, error) {
	if !hashRe.MatchString(sha) {
		return nil, 0, ErrBadHash
	}
	f, err := os.Open(s.path(sha))
	if err != nil {
		return nil, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, st.Size(), nil
}

// Has reports whether the blob exists. A malformed hash yields false.
func (s *Store) Has(sha string) bool {
	if !hashRe.MatchString(sha) {
		return false
	}
	_, err := os.Stat(s.path(sha))
	return err == nil
}

// List returns the hashes of all stored blobs (temp files of unfinished uploads are skipped).
func (s *Store) List() ([]string, error) {
	shards, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("blob: list: %w", err)
	}
	var out []string
	for _, shard := range shards {
		if !shard.IsDir() || len(shard.Name()) != 2 {
			continue
		}
		files, err := os.ReadDir(filepath.Join(s.dir, shard.Name()))
		if err != nil {
			return nil, fmt.Errorf("blob: list: %w", err)
		}
		for _, f := range files {
			name := f.Name()
			if f.Type().IsRegular() && hashRe.MatchString(name) && name[:2] == shard.Name() {
				out = append(out, name)
			}
		}
	}
	return out, nil
}

// ModTime returns when the blob file was last written.
func (s *Store) ModTime(sha string) (time.Time, error) {
	if !hashRe.MatchString(sha) {
		return time.Time{}, ErrBadHash
	}
	st, err := os.Stat(s.path(sha))
	if err != nil {
		return time.Time{}, err
	}
	return st.ModTime(), nil
}

// Remove deletes the blob; a missing blob is not an error.
func (s *Store) Remove(sha string) error {
	if !hashRe.MatchString(sha) {
		return ErrBadHash
	}
	if err := os.Remove(s.path(sha)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("blob: remove: %w", err)
	}
	return nil
}

// RemoveStaleTemps removes temp files of unfinished uploads last written more than age before now.
func (s *Store) RemoveStaleTemps(age time.Duration, now time.Time) (int, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, fmt.Errorf("blob: list temps: %w", err)
	}
	removed := 0
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) <= age {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, fmt.Errorf("blob: remove temp: %w", err)
		}
		removed++
	}
	return removed, nil
}

// CheckWritable creates and removes a temp file in the store directory.
func (s *Store) CheckWritable() error {
	f, err := os.CreateTemp(s.dir, tempPrefix+"probe-*")
	if err != nil {
		return fmt.Errorf("blob: not writable: %w", err)
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("blob: probe close: %w", err)
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("blob: probe remove: %w", err)
	}
	return nil
}
