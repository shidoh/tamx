package server

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/semver"
)

// clientFileRe names a compressed client binary in clients_dir: tamx_<os>_<arch>.gz.
var clientFileRe = regexp.MustCompile(`^tamx_([a-z0-9]+)_([a-z0-9]+)\.gz$`)

// maxClientBinary caps an uncompressed client binary read at startup.
const maxClientBinary = 512 << 20

// clientSet is the tamx binaries the server hands out for `tamx self-update`.
type clientSet struct {
	release api.ClientRelease
	paths   map[string]string // "<os>/<arch>" -> path of the .gz file
}

// loadClients reads clients_dir: a VERSION file and tamx_<os>_<arch>.gz files. It hashes
// every binary once, so a broken file stops the server at start rather than a user's update.
func loadClients(dir string) (*clientSet, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	if err != nil {
		return nil, fmt.Errorf("clients_dir: read VERSION: %w", err)
	}
	version := strings.TrimSpace(string(raw))
	if !semver.Valid(version) {
		return nil, fmt.Errorf("clients_dir: VERSION %q is not a release version", version)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("clients_dir: %w", err)
	}
	set := &clientSet{release: api.ClientRelease{Version: strings.TrimPrefix(version, "v")}, paths: map[string]string{}}
	for _, e := range entries {
		m := clientFileRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		path := filepath.Join(dir, e.Name())
		// Stat follows symlinks: mounted volumes often link their files.
		if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		size, sha, err := hashGzip(path)
		if err != nil {
			return nil, fmt.Errorf("clients_dir: %s: %w", e.Name(), err)
		}
		set.release.Files = append(set.release.Files, api.ClientFile{OS: m[1], Arch: m[2], Size: size, SHA256: sha})
		set.paths[m[1]+"/"+m[2]] = path
	}
	if len(set.release.Files) == 0 {
		return nil, fmt.Errorf("clients_dir %s: no tamx_<os>_<arch>.gz files", dir)
	}
	sort.Slice(set.release.Files, func(i, j int) bool {
		a, b := set.release.Files[i], set.release.Files[j]
		return a.OS+"/"+a.Arch < b.OS+"/"+b.Arch
	})
	return set, nil
}

// hashGzip returns the size and SHA-256 of the uncompressed content of a gzip file.
func hashGzip(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return 0, "", fmt.Errorf("not gzip: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(zr, maxClientBinary+1))
	if err != nil {
		return 0, "", fmt.Errorf("decompress: %w", err)
	}
	if n > maxClientBinary {
		return 0, "", errors.New("binary is larger than " + strconv.Itoa(maxClientBinary) + " bytes")
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func (s *server) handleClientRelease(w http.ResponseWriter, _ *http.Request) {
	if s.clients == nil {
		writeError(w, http.StatusNotFound, api.CodeNotFound, "this server does not hand out tamx binaries (clients_dir is not set)")
		return
	}
	writeJSON(w, http.StatusOK, s.clients.release)
}

func (s *server) handleClientBinary(w http.ResponseWriter, r *http.Request) {
	if s.clients == nil {
		writeError(w, http.StatusNotFound, api.CodeNotFound, "this server does not hand out tamx binaries (clients_dir is not set)")
		return
	}
	// The path values only select a map entry; they never become part of a file path.
	path, ok := s.clients.paths[r.PathValue("os")+"/"+r.PathValue("arch")]
	if !ok {
		writeError(w, http.StatusNotFound, api.CodeNotFound, "no tamx binary for this platform")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		s.fail(w, fmt.Errorf("open client binary: %w", err))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	if fi, err := f.Stat(); err == nil {
		w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	}
	_, _ = io.Copy(w, f)
}
