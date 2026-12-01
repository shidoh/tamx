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
)

const (
	dirPerm  = 0o750
	filePerm = 0o640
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
	tmp, err := os.CreateTemp(s.dir, ".put-*")
	if err != nil {
		return "", 0, fmt.Errorf("blob: temp file: %w", err)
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
	size, err = io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, s.maxSize+1))
	if err != nil {
		return "", 0, fmt.Errorf("blob: write: %w", err)
	}
	if size > s.maxSize {
		return "", 0, ErrTooLarge
	}
	if err := tmp.Chmod(filePerm); err != nil {
		return "", 0, fmt.Errorf("blob: chmod: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return "", 0, fmt.Errorf("blob: fsync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", 0, fmt.Errorf("blob: close: %w", err)
	}

	sha = hex.EncodeToString(h.Sum(nil))
	dst := s.path(sha)
	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return "", 0, fmt.Errorf("blob: create shard dir: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return "", 0, fmt.Errorf("blob: rename: %w", err)
	}
	done = true
	return sha, size, nil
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
