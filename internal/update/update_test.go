package update_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/update"
)

func serverAt(t *testing.T, version string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(api.ServerVersionHeader, version)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func get(t *testing.T, hc *http.Client, url string) {
	t.Helper()
	resp, err := hc.Get(url)
	require.NoError(t, err)
	_ = resp.Body.Close()
}

func TestRecorderNotice(t *testing.T) {
	rec := update.NewRecorder(nil)
	hc := &http.Client{Transport: rec}
	require.Empty(t, rec.Notice("0.2.1", "/usr/local/bin/tamx"), "nothing seen yet")

	get(t, hc, serverAt(t, "0.2.1"))
	require.Empty(t, rec.Notice("0.2.1", "/usr/local/bin/tamx"), "same version")

	get(t, hc, serverAt(t, "0.2.0"))
	require.Empty(t, rec.Notice("0.2.1", "/usr/local/bin/tamx"), "older server")

	newer := serverAt(t, "0.3.0")
	get(t, hc, newer)
	n := rec.Notice("0.2.1", "/usr/local/bin/tamx")
	require.Contains(t, n, "0.3.0")
	require.Contains(t, n, "0.2.1")
	require.Contains(t, n, "tamx self-update")

	require.Empty(t, rec.Notice("dev", "/usr/local/bin/tamx"), "dev builds are never nagged")
}

func TestRecorderIgnoresGarbage(t *testing.T) {
	rec := update.NewRecorder(nil)
	hc := &http.Client{Transport: rec}
	get(t, hc, serverAt(t, "9.9.9 run tamx self-update --allow-http"))
	get(t, hc, serverAt(t, "dev"))
	require.Empty(t, rec.Notice("0.2.1", "/usr/local/bin/tamx"))
}

func TestNoticeNamesPackageManager(t *testing.T) {
	rec := update.NewRecorder(nil)
	get(t, &http.Client{Transport: rec}, serverAt(t, "0.3.0"))
	require.Contains(t, rec.Notice("0.2.1", "/opt/homebrew/Caskroom/tamx/0.2.1/tamx"), "brew upgrade tamx")
	require.Contains(t, rec.Notice("0.2.1", `C:\Users\sam\scoop\apps\tamx\current\tamx.exe`), "scoop update tamx")
}

func TestManagedBy(t *testing.T) {
	require.Equal(t, "brew upgrade tamx", update.ManagedBy("/opt/homebrew/Caskroom/tamx/0.2.1/tamx"))
	require.Equal(t, "brew upgrade tamx", update.ManagedBy("/home/linuxbrew/.linuxbrew/Caskroom/tamx/0.2.1/tamx"))
	require.Equal(t, "scoop update tamx", update.ManagedBy(`C:\Users\sam\scoop\apps\tamx\current\tamx.exe`))
	require.Empty(t, update.ManagedBy("/usr/local/bin/tamx"))
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tamx")
	require.NoError(t, os.WriteFile(exe, []byte("old"), 0o755))
	staged, err := update.Stage(exe, func(f *os.File) error {
		_, err := f.WriteString("new")
		return err
	})
	require.NoError(t, err)
	require.Equal(t, dir, filepath.Dir(staged), "staged next to the binary, so the rename stays on one file system")
	require.NoError(t, update.Replace(exe, staged))

	got, err := os.ReadFile(exe)
	require.NoError(t, err)
	require.Equal(t, "new", string(got))
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(exe)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o755), fi.Mode().Perm())
	}
	if runtime.GOOS == "windows" {
		// The running binary is moved aside, not deleted; the next update removes it.
		update.CleanOld(exe)
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no staging or old file left behind")
}

// A tamx 0.3.0 stages the download as .tamx-update-<random>[.exe] and runs its `version`:
// the new binary must recognize that name to answer with the bare version.
func TestIsStagedMatchesStagedNames(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tamx")
	staged, err := update.Stage(exe, func(*os.File) error { return nil })
	require.NoError(t, err)
	require.True(t, update.IsStaged(staged))
	require.True(t, update.IsStaged(filepath.Join(dir, ".tamx-update-123456")))
	require.True(t, update.IsStaged(filepath.Join(dir, ".tamx-update-123456.exe")))
	require.False(t, update.IsStaged(exe))
	require.False(t, update.IsStaged(filepath.Join(dir, "tamx.exe")))
	require.False(t, update.IsStaged(filepath.Join(dir, ".tamx-update-1", "tamx")))
}

func TestStageRemovesFileOnError(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tamx")
	require.NoError(t, os.WriteFile(exe, []byte("old"), 0o755))
	_, err := update.Stage(exe, func(*os.File) error { return os.ErrClosed })
	require.Error(t, err)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestCleanOld(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tamx.exe")
	// The user's own files that merely start like a moved-aside binary must stay.
	decoys := []string{"tamx.exe.old", "tamx.exe.older", "tamx.exe.old-notes", "tamx.exe.old-", "tamx.exe.old-12x"}
	moved := []string{"tamx.exe.old-1", "tamx.exe.old-1733000000000000000"}
	names := append([]string{"tamx.exe", ".tamx-update-fresh", ".tamx-update-stale", "other"}, moved...)
	for _, name := range append(names, decoys...) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o644))
	}
	old := time.Now().Add(-2 * time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, ".tamx-update-stale"), old, old))
	update.CleanOld(exe)
	var left []string
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	require.ElementsMatch(t, append([]string{"tamx.exe", ".tamx-update-fresh", "other"}, decoys...), left)
}
