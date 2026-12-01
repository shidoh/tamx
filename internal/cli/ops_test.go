package cli_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/server"
)

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/readyz", r.URL.Path)
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)

	_, err := run(t, "", "healthcheck", "--url", srv.URL+"/readyz")
	require.NoError(t, err)

	status = http.StatusServiceUnavailable
	_, err = run(t, "", "healthcheck", "--url", srv.URL+"/readyz")
	require.ErrorContains(t, err, "503")

	_, err = run(t, "", "healthcheck", "--url", "http://127.0.0.1:1/readyz")
	require.Error(t, err)
}

func TestBackupCommand(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	cfgPath := filepath.Join(dir, "server.toml")
	content := fmt.Sprintf("listen = \":0\"\ndata_dir = %q\nteam = \"acme\"\n", data)
	require.NoError(t, os.WriteFile(cfgPath, []byte(content), 0o600))
	cfg, err := server.LoadConfig(cfgPath)
	require.NoError(t, err)
	_, err = server.Init(cfg, "root")
	require.NoError(t, err)

	out := filepath.Join(dir, "backup")
	require.NoError(t, os.MkdirAll(out, 0o750))
	old := []string{"tamx-20200101T000000Z.db", "tamx-20200102T000000Z.db"}
	for _, n := range old {
		require.NoError(t, os.WriteFile(filepath.Join(out, n), []byte("x"), 0o600))
	}

	stdout, err := run(t, "", "backup", "--config", cfgPath, "--out", out, "--keep", "1")
	require.NoError(t, err)
	require.Contains(t, stdout, "snapshot "+out+string(os.PathSeparator)+"tamx-")
	require.Contains(t, stdout, "attachments: 0 copied, 0 total")
	require.Contains(t, stdout, "removed 2 old snapshots")

	entries, err := os.ReadDir(out)
	require.NoError(t, err)
	var snaps int
	for _, e := range entries {
		require.NotContains(t, old, e.Name())
		if filepath.Ext(e.Name()) == ".db" {
			snaps++
		}
	}
	require.Equal(t, 1, snaps)

	_, err = run(t, "", "backup", "--config", cfgPath, "--out", out, "--keep", "-1")
	require.ErrorContains(t, err, "keep")
}
