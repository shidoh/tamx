package cli_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
)

func TestNameTakenErrors(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	_, err := run(t, meCfg, "admin", "user", "add", "ivan")
	require.EqualError(t, err, "conflict: name ivan is already taken by a user")
	_, err = run(t, meCfg, "admin", "group", "add", "ivan")
	require.EqualError(t, err, "conflict: name ivan is already taken by a user")
	_, err = run(t, meCfg, "admin", "group", "add", "devs")
	require.NoError(t, err)
	_, err = run(t, meCfg, "admin", "user", "add", "devs")
	require.EqualError(t, err, "conflict: name devs is already taken by a group")
}

func TestDisabledUserError(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "ivan")
	_, err := run(t, meCfg, "admin", "user", "disable", "ivan")
	require.NoError(t, err)
	_, err = run(t, ivanCfg, "inbox")
	require.EqualError(t, err, "unauthorized: token rejected: user is disabled or token is invalid")
}

func TestInboxArguments(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	for _, l := range []string{"0", "-1", "201"} {
		_, err := run(t, meCfg, "inbox", "--limit", l)
		require.EqualError(t, err, "--limit must be 1..200", l)
	}
	_, err := run(t, meCfg, "inbox", "--limit", "200")
	require.NoError(t, err)
	_, err = run(t, meCfg, "inbox", "--from", "ghost")
	require.EqualError(t, err, "unknown_recipients: unknown recipients: ghost")
}

func TestFolderDotSegmentsRejected(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	for _, f := range []string{".", "..", "a/../b", "x/."} {
		_, err := run(t, meCfg, "rules", "add", "--from", "ivan", "--folder", f)
		require.ErrorContains(t, err, "bad_request", f)
	}
	_, err := run(t, meCfg, "rules", "add", "--from", "ivan", "--folder", "a.b/c..d")
	require.NoError(t, err)
}

func TestRulesAddThreadByLetterNumber(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	out, err := run(t, meCfg, "send", "--to", "ivan", "--subject", "s", "--body", "b")
	require.NoError(t, err)
	ref := strings.Fields(out)[1]
	_, err = run(t, meCfg, "rules", "add", "--thread", ref, "--folder", "Later")
	require.NoError(t, err)
	out, err = run(t, meCfg, "rules", "list")
	require.NoError(t, err)
	require.Contains(t, out, "thread=")

	_, err = run(t, meCfg, "rules", "add", "--thread", "x", "--folder", "Later")
	require.ErrorContains(t, err, "bad letter number")
}

func TestInvalidNumber(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	_, err := run(t, meCfg, "rules", "delete", "abc")
	require.EqualError(t, err, `invalid number "abc"`)
}

func TestNoDuplicatedOpenError(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	missing := filepath.Join(t.TempDir(), "nope.txt")
	_, err := run(t, meCfg, "send", "--to", "ivan", "--subject", "s", "--body", "b", "--file", missing)
	require.Error(t, err)
	require.Equal(t, 1, strings.Count(err.Error(), "open "), err.Error())
}

func TestLoginKeepsInboxDirUnset(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "c.toml")
	_, err := run(t, cfgPath, "login", "--server", e.url, "--token", e.tokens["me"])
	require.NoError(t, err)
	raw, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "inbox_dir")
	cfg, err := config.Load(cfgPath)
	require.NoError(t, err)
	require.NotEmpty(t, cfg.InboxDir, "the default still applies when loading")
}

func TestInitPrintsTokenAlone(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "server.toml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(fmt.Sprintf("listen = \":0\"\ndata_dir = %q\nteam = \"acme\"\n", filepath.Join(dir, "data"))), 0o600))
	stdout, stderr, err := runBoth(t, "", "init", "--config", cfgPath, "--admin", "root")
	require.NoError(t, err)
	require.Regexp(t, `^[A-Za-z0-9_-]{43}\n$`, stdout)
	require.Contains(t, stderr, "Admin token (shown once):")
}

func TestInitValidatesTLSPair(t *testing.T) {
	dir := t.TempDir()
	cert, key := writeTLSPair(t, dir)
	other, _ := writeTLSPair(t, filepath.Join(dir, "other"))
	write := func(c, k string) string {
		p := filepath.Join(t.TempDir(), "server.toml")
		content := fmt.Sprintf("listen = \":0\"\ndata_dir = %q\nteam = \"acme\"\ntls_cert = %q\ntls_key = %q\n", filepath.Join(t.TempDir(), "data"), c, k)
		require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
		return p
	}
	_, _, err := runBoth(t, "", "init", "--config", write(other, key), "--admin", "root")
	require.ErrorContains(t, err, "tls")
	_, _, err = runBoth(t, "", "init", "--config", write(cert, ""), "--admin", "root")
	require.ErrorContains(t, err, "tls_cert and tls_key")
	_, _, err = runBoth(t, "", "init", "--config", write(cert, key), "--admin", "root")
	require.NoError(t, err)
}

func writeTLSPair(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tamx.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	require.NoError(t, err)
	kb, err := x509.MarshalECPrivateKey(k)
	require.NoError(t, err)
	certPath, keyPath = filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600))
	return certPath, keyPath
}

func TestHealthcheckPositionalURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	t.Cleanup(srv.Close)
	out, err := run(t, "", "healthcheck", srv.URL+"/readyz")
	require.NoError(t, err)
	require.Equal(t, "ok\n", out)
	_, err = run(t, "", "healthcheck", "--url", srv.URL, srv.URL)
	require.Error(t, err)
}
