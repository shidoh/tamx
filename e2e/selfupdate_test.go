//go:build e2e

package e2e

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// buildVersion builds tamx reporting version into dir.
func buildVersion(t *testing.T, dir, version string) string {
	t.Helper()
	out := filepath.Join(dir, "tamx-"+version)
	build := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", out, "./cmd/tamx")
	build.Dir = ".."
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	b, err := build.CombinedOutput()
	require.NoError(t, err, "%s", b)
	return out
}

// TestSelfUpdate: a server of 9.9.9 that hands out its own binary; a user on 0.0.1 is told
// about the new version and updates in place.
func TestSelfUpdate(t *testing.T) {
	bins := t.TempDir()
	newBin := buildVersion(t, bins, "9.9.9")

	clients := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(clients, "VERSION"), []byte("9.9.9\n"), 0o644))
	raw, err := os.ReadFile(newBin)
	require.NoError(t, err)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, err = zw.Write(raw)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	name := fmt.Sprintf("tamx_%s_%s.gz", runtime.GOOS, runtime.GOARCH)
	require.NoError(t, os.WriteFile(filepath.Join(clients, name), gz.Bytes(), 0o644))

	url, token := startVersionServer(t, newBin, clients)

	home := t.TempDir()
	oldBin := filepath.Join(home, "tamx")
	old, err := os.ReadFile(buildVersion(t, bins, "0.0.1"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(oldBin, old, 0o755))

	cfg := filepath.Join(home, "config.toml")
	env := []string{"TAMX_CONFIG=" + cfg}
	runBin(t, oldBin, env, "login", "--server", url, "--token", token)

	_, stderr := runBin(t, oldBin, env, "inbox")
	require.Contains(t, stderr, "tamx 9.9.9 is available")
	require.Contains(t, stderr, "tamx self-update")

	out, _ := runBin(t, oldBin, env, "self-update", "--check")
	require.Contains(t, out, "9.9.9 is available")

	out, _ = runBin(t, oldBin, env, "self-update")
	require.Contains(t, out, "Updated tamx 0.0.1 -> 9.9.9")
	out, _ = runBin(t, oldBin, env, "version")
	require.Equal(t, "Client Version: 9.9.9", strings.SplitN(out, "\n", 2)[0])

	out, stderr = runBin(t, oldBin, env, "self-update")
	require.Contains(t, out, "up to date")
	require.Empty(t, stderr)
}

func runBin(t *testing.T, bin string, env []string, args ...string) (stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), env...)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	require.NoError(t, cmd.Run(), "tamx %v: %s", args, e.String())
	return strings.TrimSpace(o.String()), strings.TrimSpace(e.String())
}

// startVersionServer runs bin as a server handing out the binaries in clients.
func startVersionServer(t *testing.T, bin, clients string) (url, adminToken string) {
	t.Helper()
	dir := t.TempDir()
	addr := freeAddr(t)
	cfg := filepath.Join(dir, "server.toml")
	body := fmt.Sprintf("listen = %q\ndata_dir = %q\nteam = \"acme\"\nclients_dir = %q\n", addr, filepath.Join(dir, "data"), clients)
	require.NoError(t, os.WriteFile(cfg, []byte(body), 0o600))
	adminToken, _ = runBin(t, bin, nil, "init", "--config", cfg, "--admin", "sam")

	srv := exec.Command(bin, "serve", "--config", cfg)
	var log bytes.Buffer
	srv.Stdout, srv.Stderr = &log, &log
	require.NoError(t, srv.Start())
	exited := make(chan struct{})
	go func() { _ = srv.Wait(); close(exited) }()
	t.Cleanup(func() { _ = srv.Process.Kill(); <-exited })

	url = "http://" + addr
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatalf("server exited early:\n%s", log.String())
		default:
		}
		if resp, err := http.Get(url + "/api/v1/version"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return url, adminToken
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("server did not answer in 10s:\n%s", log.String())
	return "", ""
}
