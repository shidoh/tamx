package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

type statusBody struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func TestHealthz(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, "", http.MethodGet, "/healthz", nil, "X-Tamx-Api", "2")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, statusBody{Status: "ok"}, decode[statusBody](t, resp))

	resp = e.do(t, "", http.MethodGet, "/readyz", nil, "X-Tamx-Api", "2")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, statusBody{Status: "ok"}, decode[statusBody](t, resp))
}

func TestReadyzFailsWhenBlobsNotWritable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ignores directory permission bits")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	e := newEnv(t)
	blobs := filepath.Join(e.dir, "blobs")
	require.NoError(t, os.Chmod(blobs, 0o500))
	t.Cleanup(func() { _ = os.Chmod(blobs, 0o750) })

	resp := e.do(t, "", http.MethodGet, "/readyz", nil)
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	b := decode[statusBody](t, resp)
	require.Equal(t, "not_ready", b.Status)
	require.Contains(t, b.Reason, "blobs")

	entries, err := os.ReadDir(blobs)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestReadyzFailsWhenDBClosed(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.db.Close())
	resp := e.do(t, "", http.MethodGet, "/readyz", nil)
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	b := decode[statusBody](t, resp)
	require.Equal(t, "not_ready", b.Status)
	require.Contains(t, b.Reason, "database")
}

func TestJSONLogs(t *testing.T) {
	e := newEnv(t)
	var buf bytes.Buffer
	log, err := NewLogger("json", &buf)
	require.NoError(t, err)
	srv := httptest.NewServer(newHandler(e.cfg, e.db, nil, log, nil))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/v1/version")
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	sc := bufio.NewScanner(&buf)
	require.True(t, sc.Scan(), "no log line")
	var rec map[string]any
	require.NoError(t, json.Unmarshal(sc.Bytes(), &rec), "log line is not JSON: %s", sc.Text())
	require.Equal(t, "request", rec["msg"])
	require.Equal(t, "/api/v1/version", rec["path"])
	require.EqualValues(t, 200, rec["status"])
}

func TestLoadConfigLogFormat(t *testing.T) {
	base := "team = \"acme\"\ndata_dir = \"/d\"\n"
	for format, ok := range map[string]bool{"": true, "text": true, "json": true, "xml": false} {
		p := filepath.Join(t.TempDir(), "server.toml")
		content := base
		if format != "" {
			content += "log_format = \"" + format + "\"\n"
		}
		require.NoError(t, writeFile(p, content))
		cfg, err := LoadConfig(p)
		if !ok {
			require.ErrorContains(t, err, "log_format", format)
			continue
		}
		require.NoError(t, err, format)
		want := format
		if want == "" {
			want = "text"
		}
		require.Equal(t, want, cfg.LogFormat)
	}
	_, err := NewLogger("xml", &bytes.Buffer{})
	require.Error(t, err)
}
