package cli_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/cli"
	"github.com/shidoh/tamx/internal/config"
)

func TestVersionShowsClientAndServer(t *testing.T) {
	withVersions(t, "1.2.3", "0.3.0")
	e := newEnv(t)
	cfg, _ := e.login(t, "me")
	out, stderr, code := runWith(t, cli.Deps{ConfigPath: cfg, HTTP: http.DefaultClient}, "version")
	require.Zero(t, code, stderr)
	require.Equal(t, "Client Version: 1.2.3\nServer Version: 0.3.0\n", out)
	require.Empty(t, stderr, "version prints no update notice")
}

func TestVersionClientOnlyNeedsNoConfig(t *testing.T) {
	withVersions(t, "1.2.3", "0.3.0")
	missing := filepath.Join(t.TempDir(), "none.toml")
	out, stderr, code := runWith(t, cli.Deps{ConfigPath: missing}, "version", "--client")
	require.Zero(t, code, stderr)
	require.Equal(t, "Client Version: 1.2.3\n", out)
}

func TestVersionBeforeLoginPrintsClientAndSucceeds(t *testing.T) {
	withVersions(t, "1.2.3", "0.3.0")
	missing := filepath.Join(t.TempDir(), "none.toml")
	out, stderr, code := runWith(t, cli.Deps{ConfigPath: missing}, "version")
	require.Zero(t, code, stderr)
	require.Equal(t, "Client Version: 1.2.3\n", out)
	require.Contains(t, stderr, "tamx login")
}

func TestVersionOnePerAccount(t *testing.T) {
	withVersions(t, "1.2.3", "0.3.0")
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(), DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
		},
	}))
	deps := cli.Deps{ConfigPath: cfgPath, HTTP: http.DefaultClient}

	out, _, code := runWith(t, deps, "version")
	require.Zero(t, code)
	require.Equal(t, "Client Version: 1.2.3\nServer Version (work): 0.3.0\nServer Version (home): 0.3.0\n", out)

	out, _, code = runWith(t, deps, "--account", "home", "version")
	require.Zero(t, code)
	require.Equal(t, "Client Version: 1.2.3\nServer Version: 0.3.0\n", out)
}

func TestVersionWithUnreachableServer(t *testing.T) {
	withVersions(t, "1.2.3", "0.3.0")
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(),
		Accounts: []config.Account{{Name: "default", ServerURL: gone.URL, Token: "t", Team: "acme"}},
	}))
	out, stderr, code := runWith(t, cli.Deps{ConfigPath: cfgPath, HTTP: http.DefaultClient}, "version")
	require.Equal(t, 1, code)
	require.Equal(t, "Client Version: 1.2.3\n", out)
	// Our wording and the address only: the OS phrases the refusal differently on Windows.
	require.Contains(t, stderr, "server version: account default: GET /api/v1/version")
	require.Contains(t, stderr, gone.URL+"/api/v1/version")
}

// An older tamx checks a downloaded binary by running its `version` and comparing the whole
// output with the version it expects: the staged download must still answer with it alone.
func TestVersionOfStagedDownloadIsBare(t *testing.T) {
	withVersions(t, "1.2.3", "0.3.0")
	missing := filepath.Join(t.TempDir(), "none.toml")
	exe := filepath.Join(t.TempDir(), ".tamx-update-123456")
	out, stderr, code := runWith(t, cli.Deps{ConfigPath: missing, Executable: exe}, "version")
	require.Zero(t, code, stderr)
	require.Equal(t, "1.2.3\n", out)
}

// oldServerConfig is a client config for a fake tamx 0.1.1 server, from before delete and
// ranges; moves counts the moves that reached it.
func oldServerConfig(t *testing.T, moves *int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/version"):
			_ = json.NewEncoder(w).Encode(api.VersionInfo{API: 1, Server: "0.1.1", MaxAttachment: 1 << 20})
		case strings.HasSuffix(r.URL.Path, "/messages/delete"):
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		case strings.HasSuffix(r.URL.Path, "/messages/move"):
			*moves++
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(),
		Accounts: []config.Account{{Name: "default", ServerURL: srv.URL, Token: "t", Team: "acme"}},
	}))
	return cfgPath
}

func TestOldServerErrors(t *testing.T) {
	moves := 0
	cfgPath := oldServerConfig(t, &moves)

	_, err := run(t, cfgPath, "delete", "acme#1")
	require.ErrorContains(t, err, "(tamx 0.1.1) does not support delete; it needs tamx server 0.2.0 or newer")

	_, err = run(t, cfgPath, "move", "--to-folder", "Archive", "acme#4-8")
	require.ErrorContains(t, err, "(tamx 0.1.1) does not support letter ranges")
	require.Zero(t, moves)

	out, err := run(t, cfgPath, "move", "--to-folder", "Archive", "acme#4")
	require.NoError(t, err)
	require.Equal(t, "Moved 1 message(s) to Archive.\n", out)
}
