package cli_test

import (
	"encoding/pem"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
	"github.com/shidoh/tamx/internal/config"
)

// tlsEnv is newEnv served over HTTPS by a certificate no system trusts; caFile is its CA in PEM.
func tlsEnv(t *testing.T, e *env) (caFile string) {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	plain := e.server
	srv.Config.Handler = plain.Config.Handler
	srv.StartTLS()
	t.Cleanup(srv.Close)
	e.url = srv.URL
	caFile = filepath.Join(t.TempDir(), "ca.pem")
	block := &pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}
	require.NoError(t, os.WriteFile(caFile, pem.EncodeToMemory(block), 0o600))
	return caFile
}

// saveTLS writes a config for user on the HTTPS server with caFile.
func saveTLS(t *testing.T, e *env, user, caFile string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), user+".toml")
	require.NoError(t, config.Save(path, config.Client{
		Accounts: []config.Account{{Name: "default", ServerURL: e.url, Token: e.tokens[user], CAFile: caFile}},
		InboxDir: filepath.Join(t.TempDir(), "inbox"), Machine: "laptop",
	}))
	return path
}

func TestCAFileTrustsPrivateServer(t *testing.T) {
	e := newEnv(t)
	ca := tlsEnv(t, e)

	_, stderr, code := runWith(t, cli.Deps{ConfigPath: saveTLS(t, e, "me", "")}, "directory")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "certificate")

	stdout, stderr, code := runWith(t, cli.Deps{ConfigPath: saveTLS(t, e, "me", ca)}, "directory")
	require.Zero(t, code, stderr)
	require.Contains(t, stdout, "jack")
}

func TestCAFileKeepsUpdateNotice(t *testing.T) {
	withVersions(t, "0.2.1", "0.3.0")
	e := newEnv(t)
	ca := tlsEnv(t, e)
	_, stderr, code := runWith(t, cli.Deps{ConfigPath: saveTLS(t, e, "me", ca), Executable: "/usr/local/bin/tamx"}, "inbox")
	require.Zero(t, code, stderr)
	require.Contains(t, stderr, "tamx 0.3.0 is available")
}

func TestCAFileBadFileNamed(t *testing.T) {
	e := newEnv(t)
	tlsEnv(t, e)
	missing := filepath.Join(t.TempDir(), "missing.pem")
	_, stderr, code := runWith(t, cli.Deps{ConfigPath: saveTLS(t, e, "me", missing)}, "inbox")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "ca_file")
	require.Contains(t, stderr, "missing.pem")

	junk := filepath.Join(t.TempDir(), "junk.pem")
	require.NoError(t, os.WriteFile(junk, []byte("not a certificate"), 0o600))
	_, stderr, code = runWith(t, cli.Deps{ConfigPath: saveTLS(t, e, "me", junk)}, "inbox")
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "junk.pem")
	require.Contains(t, stderr, "no PEM certificate")
}

func TestLoginCAFile(t *testing.T) {
	e := newEnv(t)
	ca := tlsEnv(t, e)
	path := filepath.Join(t.TempDir(), "config.toml")
	deps := cli.Deps{ConfigPath: path}

	junk := filepath.Join(t.TempDir(), "junk.pem")
	require.NoError(t, os.WriteFile(junk, []byte("junk"), 0o600))
	_, stderr, code := runWith(t, deps, "login", "--server", e.url, "--token", e.tokens["me"], "--ca-file", junk)
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "junk.pem")
	_, err := os.Stat(path)
	require.True(t, os.IsNotExist(err), "config must not be saved on a failed login")

	_, stderr, code = runWith(t, deps, "login", "--server", e.url, "--token", e.tokens["me"], "--ca-file", ca)
	require.Zero(t, code, stderr)
	got, err := config.Read(path)
	require.NoError(t, err)
	require.Equal(t, ca, got.Accounts[0].CAFile)

	// a later login without --ca-file keeps it (and needs it to reach the server)
	_, stderr, code = runWith(t, deps, "login", "--server", e.url, "--token", e.tokens["me"])
	require.Zero(t, code, stderr)
	got, err = config.Read(path)
	require.NoError(t, err)
	require.Equal(t, ca, got.Accounts[0].CAFile)
}

func TestLoginCAFileStoredAbsolute(t *testing.T) {
	e := newEnv(t)
	ca := tlsEnv(t, e)
	t.Chdir(filepath.Dir(ca))
	path := filepath.Join(t.TempDir(), "config.toml")
	_, stderr, code := runWith(t, cli.Deps{ConfigPath: path}, "login", "--server", e.url, "--token", e.tokens["me"], "--ca-file", filepath.Base(ca))
	require.Zero(t, code, stderr)
	got, err := config.Read(path)
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(got.Accounts[0].CAFile), got.Accounts[0].CAFile)
}

func TestSelfUpdateOverHTTPSWithCAFile(t *testing.T) {
	withVersions(t, "0.2.1", "0.3.0")
	e := newEnvClients(t, "0.3.0")
	ca := tlsEnv(t, e)
	exe := filepath.Join(t.TempDir(), "tamx")
	_, stderr, code := runWith(t, cli.Deps{ConfigPath: saveTLS(t, e, "me", ca), Executable: exe}, "self-update")
	// the fake binary is downloaded and checked over HTTPS, then refused because it does not run
	require.Equal(t, 1, code)
	require.Contains(t, stderr, "does not run")
}

// savedCA is the ca_file of the only account of the config at path.
func savedCA(t *testing.T, path string) string {
	t.Helper()
	got, err := config.Read(path)
	require.NoError(t, err)
	require.Len(t, got.Accounts, 1)
	return got.Accounts[0].CAFile
}

// An old private CA is not carried over to another server URL.
func TestLoginToAnotherServerDropsTheSavedCAFile(t *testing.T) {
	old := newEnv(t)
	ca := tlsEnv(t, old)
	path := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, path, old, "me", "--ca-file", ca)
	moved := newEnv(t)

	_, stderr, code := runWith(t, cli.Deps{ConfigPath: path}, "login", "--server", moved.url, "--token", moved.tokens["me"], "--replace")

	require.Zero(t, code, stderr)
	require.Empty(t, savedCA(t, path))
	require.Contains(t, stderr, "warning: the saved ca_file "+ca+" of account default is not used for "+moved.url+
		": it was saved for "+old.url+"; pass --ca-file if the new server needs it\n")
}

func TestLoginPreservesEscapedSlashWhenComparingCAFileScope(t *testing.T) {
	e := newEnv(t)
	ca := tlsEnv(t, e)
	root := e.url
	e.url += "/%2F"
	path := saveTLS(t, e, "me", ca)

	_, stderr, code := runWith(t, cli.Deps{ConfigPath: path}, "login", "--server", root, "--token", e.tokens["me"], "--replace")

	require.Equal(t, 1, code)
	require.Contains(t, stderr, "certificate")
	require.Equal(t, e.url, savedAccounts(t, path)[0].ServerURL)
}

// The CA that verifies the new server follows the same rule: the saved one is not trusted for it.
func TestLoginToAnotherServerDoesNotTrustTheSavedCAFile(t *testing.T) {
	e := newEnv(t)
	ca := tlsEnv(t, e)
	path := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, path, e, "me", "--ca-file", ca)
	old := e.url
	tlsEnv(t, e) // the same data on another URL, signed by the same private CA
	require.NotEqual(t, old, e.url)

	_, stderr, code := runWith(t, cli.Deps{ConfigPath: path}, "login", "--server", e.url, "--token", e.tokens["me"], "--replace")

	require.Equal(t, 1, code)
	require.Contains(t, stderr, "pass --ca-file")
	require.Contains(t, stderr, "certificate")
	require.Equal(t, ca, savedCA(t, path), "a failed login changes nothing")

	_, stderr, code = runWith(t, cli.Deps{ConfigPath: path}, "login", "--server", e.url, "--token", e.tokens["me"], "--replace", "--ca-file", ca)
	require.Zero(t, code, stderr)
	require.Equal(t, ca, savedCA(t, path))
	require.NotContains(t, stderr, "saved ca_file")
}
