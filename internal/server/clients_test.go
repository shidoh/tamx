package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// writeClients makes a clients_dir with a VERSION file and gzip-compressed binaries.
func writeClients(t *testing.T, version string, bins map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "VERSION"), []byte(version+"\n"), 0o644))
	for name, content := range bins {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, err := zw.Write(content)
		require.NoError(t, err)
		require.NoError(t, zw.Close())
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644))
	}
	return dir
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestServerVersionHeader(t *testing.T) {
	old := Version
	Version = "1.2.3"
	t.Cleanup(func() { Version = old })
	e := newEnv(t)
	for _, path := range []string{"/api/v1/version", "/api/v1/me", "/api/v1/nope", "/healthz"} {
		resp := e.do(t, "", http.MethodGet, path, nil)
		require.Equal(t, "1.2.3", resp.Header.Get(api.ServerVersionHeader), path)
	}
}

func TestClientReleaseDisabled(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, "", http.MethodGet, "/api/v1/client", nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	resp = e.do(t, "", http.MethodGet, "/api/v1/client/linux/amd64", nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestClientReleaseServed(t *testing.T) {
	linux := []byte("linux binary")
	win := []byte("windows binary")
	dir := writeClients(t, "0.3.0", map[string][]byte{
		"tamx_linux_amd64.gz":   linux,
		"tamx_windows_arm64.gz": win,
		"README":                []byte("ignored"),
	})
	e := newEnvCfg(t, func(c *Config) { c.ClientsDir = dir })

	resp := e.do(t, "", http.MethodGet, "/api/v1/client", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	rel := decode[api.ClientRelease](t, resp)
	require.Equal(t, api.ClientRelease{Version: "0.3.0", Files: []api.ClientFile{
		{OS: "linux", Arch: "amd64", Size: int64(len(linux)), SHA256: sum(linux)},
		{OS: "windows", Arch: "arm64", Size: int64(len(win)), SHA256: sum(win)},
	}}, rel)

	resp = e.do(t, "", http.MethodGet, "/api/v1/client/linux/amd64", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "application/gzip", resp.Header.Get("Content-Type"))
	zr, err := gzip.NewReader(resp.Body)
	require.NoError(t, err)
	got, err := io.ReadAll(zr)
	require.NoError(t, err)
	require.Equal(t, linux, got)

	for _, path := range []string{"/api/v1/client/darwin/amd64", "/api/v1/client/..%2F..%2Fetc/passwd", "/api/v1/client/linux/AMD64"} {
		resp = e.do(t, "", http.MethodGet, path, nil)
		require.Equal(t, http.StatusNotFound, resp.StatusCode, path)
	}
}

func TestLoadClientsErrors(t *testing.T) {
	_, err := loadClients(t.TempDir()) // no VERSION
	require.ErrorContains(t, err, "VERSION")

	dir := writeClients(t, "dev", nil)
	_, err = loadClients(dir)
	require.ErrorContains(t, err, "not a release version")

	dir = writeClients(t, "0.3.0", nil)
	_, err = loadClients(dir)
	require.ErrorContains(t, err, "no tamx_<os>_<arch>.gz")

	dir = writeClients(t, "0.3.0", nil)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tamx_linux_amd64.gz"), []byte("not gzip"), 0o644))
	_, err = loadClients(dir)
	require.ErrorContains(t, err, "tamx_linux_amd64.gz")
}

// A client announcing another API version can still fetch a release to update itself, while
// the rest of the API turns it away.
func TestClientReleaseIgnoresAPIVersion(t *testing.T) {
	linux := []byte("linux binary")
	dir := writeClients(t, "0.3.0", map[string][]byte{"tamx_linux_amd64.gz": linux})
	e := newEnvCfg(t, func(c *Config) { c.ClientsDir = dir })
	other := strconv.Itoa(api.Version + 1)

	resp := e.do(t, "me", http.MethodGet, "/api/v1/client", nil, api.VersionHeader, other)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "0.3.0", decode[api.ClientRelease](t, resp).Version)

	resp = e.do(t, "me", http.MethodGet, "/api/v1/client/linux/amd64", nil, api.VersionHeader, other)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "application/gzip", resp.Header.Get("Content-Type"))

	resp = e.do(t, "me", http.MethodGet, "/api/v1/me", nil, api.VersionHeader, other)
	requireError(t, resp, http.StatusUpgradeRequired, api.CodeAPIVersion)
}
