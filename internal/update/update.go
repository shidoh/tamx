// Package update tells the user when a server runs a newer tamx, and replaces the running
// binary for `tamx self-update`.
package update

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/semver"
)

// Recorder is an http.RoundTripper that remembers the tamx version each server names in
// its answers (api.ServerVersionHeader).
type Recorder struct {
	next http.RoundTripper
	seen *seenVersions // shared with the copies made by Over
}

type seenVersions struct {
	mu      sync.Mutex
	servers map[string]string // scheme://host -> version
}

// NewRecorder wraps next (nil means http.DefaultTransport).
func NewRecorder(next http.RoundTripper) *Recorder {
	if next == nil {
		next = http.DefaultTransport
	}
	return &Recorder{next: next, seen: &seenVersions{servers: map[string]string{}}}
}

// Unwrap returns the RoundTripper the recorder sends through.
func (r *Recorder) Unwrap() http.RoundTripper { return r.next }

// Over returns a recorder that sends through next and remembers into the same versions as r,
// so a client with its own transport (a server's CA) still feeds the update notice.
func (r *Recorder) Over(next http.RoundTripper) http.RoundTripper {
	return &Recorder{next: next, seen: r.seen}
}

// RoundTrip implements http.RoundTripper.
func (r *Recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	// Only well-formed versions are kept: the value is printed to the user later.
	if v := resp.Header.Get(api.ServerVersionHeader); semver.Valid(v) {
		r.seen.mu.Lock()
		r.seen.servers[req.URL.Scheme+"://"+req.URL.Host] = strings.TrimPrefix(v, "v")
		r.seen.mu.Unlock()
	}
	return resp, nil
}

// newest returns the newest server version newer than own, and that server.
func (r *Recorder) newest(own string) (version, server string) {
	r.seen.mu.Lock()
	defer r.seen.mu.Unlock()
	for srv, v := range r.seen.servers {
		if c, ok := semver.Compare(v, own); !ok || c <= 0 {
			continue
		}
		if c, _ := semver.Compare(v, version); version == "" || c > 0 || (c == 0 && srv < server) {
			version, server = v, srv
		}
	}
	return version, server
}

// Notice is a one-line hint that a server runs a newer tamx than own, or "" when none does
// (or own is not a release, as in development builds). exe is the running binary: it
// decides whether to suggest self-update or the package manager that installed it.
func (r *Recorder) Notice(own, exe string) string {
	v, srv := r.newest(own)
	if v == "" {
		return ""
	}
	how := ManagedBy(exe)
	if how == "" {
		how = "tamx self-update"
	}
	return fmt.Sprintf("tamx %s is available (the server %s runs it), this is %s: update with `%s`", v, srv, own, how)
}

// ManagedBy returns the command that updates a binary a package manager installed at exe,
// or "" for a binary installed by hand.
func ManagedBy(exe string) string {
	p := strings.ToLower(filepath.ToSlash(strings.ReplaceAll(exe, `\`, "/")))
	switch {
	case strings.Contains(p, "/caskroom/") || strings.Contains(p, "/cellar/"):
		return "brew upgrade tamx"
	case strings.Contains(p, "/scoop/apps/"):
		return "scoop update tamx"
	}
	return ""
}

// Stage writes a new binary next to exe through write and returns its path; the file is
// executable and removed again if write fails.
func Stage(exe string, write func(*os.File) error) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(exe), stagePrefix+"*"+filepath.Ext(exe))
	if err != nil {
		return "", fmt.Errorf("stage the new binary next to %s: %w", exe, err)
	}
	path := f.Name()
	err = write(f)
	if err == nil {
		err = f.Sync() // the rename must never install a binary that is not on disk yet
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(path, 0o755)
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// IsStaged reports whether exe is a binary self-update downloaded and has not installed yet.
func IsStaged(exe string) bool { return strings.HasPrefix(filepath.Base(exe), stagePrefix) }

const (
	// stagePrefix names a binary being downloaded next to the one it replaces.
	stagePrefix = ".tamx-update-"
	// oldSuffix names the previous binary Windows keeps until it stops running.
	oldSuffix = ".old"
)

// Replace puts the staged binary in place of exe. Windows cannot overwrite a running
// program but can rename it, so the old one is moved aside first and removed later.
func Replace(exe, staged string) error {
	if runtime.GOOS == "windows" {
		// A unique name: an agent may still run the binary an earlier update moved aside.
		old := fmt.Sprintf("%s%s-%d", exe, oldSuffix, time.Now().UnixNano())
		if err := os.Rename(exe, old); err != nil {
			_ = os.Remove(staged)
			return fmt.Errorf("move the running binary aside: %w", err)
		}
		if err := os.Rename(staged, exe); err != nil {
			_ = os.Rename(old, exe)
			_ = os.Remove(staged)
			return fmt.Errorf("install the new binary: %w", err)
		}
		return nil
	}
	if err := os.Rename(staged, exe); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("install the new binary: %w", err)
	}
	return nil
}

// CleanOld removes what earlier updates left next to exe: binaries Windows moved aside
// (those still running stay) and downloads interrupted more than an hour ago.
func CleanOld(exe string) {
	dir := filepath.Dir(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	base := filepath.Base(exe)
	for _, e := range entries {
		name := e.Name()
		switch {
		case isMovedAside(name, base):
			_ = os.Remove(filepath.Join(dir, name))
		case strings.HasPrefix(name, stagePrefix):
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > staleStage {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}
}

// isMovedAside reports whether name is exactly what Replace calls a binary it moved
// aside, <base>.old-<digits>, so a user's own file like tamx.old-notes is never removed.
func isMovedAside(name, base string) bool {
	digits, ok := strings.CutPrefix(name, base+oldSuffix+"-")
	if !ok || digits == "" {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// staleStage is how old a staged download must be to count as abandoned.
const staleStage = time.Hour
