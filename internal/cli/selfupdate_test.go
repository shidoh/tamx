package cli_test

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/server"
)

func runWith(t *testing.T, deps cli.Deps, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errb bytes.Buffer
	deps.Stdout, deps.Stderr = &out, &errb
	code = cli.Run(hermetic(deps), args)
	return out.String(), errb.String(), code
}

func withVersions(t *testing.T, client, srv string) {
	t.Helper()
	oldC, oldS := cli.Version, server.Version
	cli.Version, server.Version = client, srv
	t.Cleanup(func() { cli.Version, server.Version = oldC, oldS })
}

func TestUpdateNoticeAfterCommand(t *testing.T) {
	withVersions(t, "0.2.1", "0.3.0")
	e := newEnv(t)
	cfg, _ := e.login(t, "me")
	deps := cli.Deps{ConfigPath: cfg, HTTP: http.DefaultClient, Executable: "/usr/local/bin/tamx"}

	_, stderr, code := runWith(t, deps, "inbox")
	require.Zero(t, code)
	require.Contains(t, stderr, "tamx 0.3.0 is available")
	require.Contains(t, stderr, "`tamx self-update`")

	deps.Executable = "/opt/homebrew/Caskroom/tamx/0.2.1/tamx"
	_, stderr, _ = runWith(t, deps, "inbox")
	require.Contains(t, stderr, "`brew upgrade tamx`")
}

func TestNoNoticeForSameVersion(t *testing.T) {
	withVersions(t, "0.3.0", "0.3.0")
	e := newEnv(t)
	cfg, _ := e.login(t, "me")
	_, stderr, code := runWith(t, cli.Deps{ConfigPath: cfg, HTTP: http.DefaultClient}, "inbox")
	require.Zero(t, code)
	require.Empty(t, stderr)
}

func TestSelfUpdateRefusals(t *testing.T) {
	withVersions(t, "0.2.1", "0.3.0")
	e := newEnv(t)
	cfg, _ := e.login(t, "me")
	exe := filepath.Join(t.TempDir(), "tamx")

	_, stderr, code := runWith(t, cli.Deps{ConfigPath: cfg, HTTP: http.DefaultClient, Executable: exe}, "self-update")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "clients_dir is not set")

	_, stderr, code = runWith(t, cli.Deps{ConfigPath: cfg, Executable: "/opt/homebrew/Caskroom/tamx/0.2.1/tamx"}, "self-update")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "brew upgrade tamx")

	remote := filepath.Join(t.TempDir(), "remote.toml")
	require.NoError(t, config.Save(remote, config.Client{Accounts: []config.Account{{Name: "default", ServerURL: "http://tamx.example.com", Token: "x"}}, Machine: "laptop"}))
	_, stderr, code = runWith(t, cli.Deps{ConfigPath: remote, Executable: exe}, "self-update")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "plain HTTP")
	require.Contains(t, stderr, "--allow-http")
}

func TestSelfUpdateRefusesDevBuild(t *testing.T) {
	withVersions(t, "dev", "0.3.0")
	e := newEnvClients(t, "0.3.0")
	cfg, _ := e.login(t, "me")
	_, stderr, code := runWith(t, cli.Deps{ConfigPath: cfg, Executable: filepath.Join(t.TempDir(), "tamx")}, "self-update")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "development build")
	require.Contains(t, stderr, "--force")
}

// newEnvClients is newEnv with a server that hands out a (fake) tamx of version.
func newEnvClients(t *testing.T, version string) *env {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "VERSION"), []byte(version), 0o644))
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, err := zw.Write([]byte("not really tamx"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tamx_"+runtime.GOOS+"_"+runtime.GOARCH+".gz"), buf.Bytes(), 0o644))
	return newEnvWith(t, "acme", func(c *server.Config) { c.ClientsDir = dir })
}
