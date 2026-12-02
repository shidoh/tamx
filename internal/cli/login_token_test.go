package cli_test

import (
	"bytes"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
	"github.com/shidoh/tamx/internal/config"
)

func runIn(t *testing.T, stdin, cfgPath string, args ...string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	root := cli.NewRoot(hermetic(cli.Deps{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb, ConfigPath: cfgPath, HTTP: http.DefaultClient}))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// The token should not have to appear in argv (visible in ps and shell history).
func TestLoginTokenFromStdin(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	out, err := runIn(t, e.tokens["me"]+"\n", cfgPath, "login", "--server", e.url, "--token", "-")
	require.NoError(t, err)
	require.Equal(t, "Logged in as me@acme.\n", out)
	got, err := config.Load(cfgPath)
	require.NoError(t, err)
	require.Equal(t, e.tokens["me"], got.Accounts[0].Token)

	_, err = runIn(t, "\n", cfgPath, "login", "--server", e.url, "--token", "-")
	require.ErrorContains(t, err, "empty token")
}

func TestLoginTokenFromEnv(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("TAMX_TOKEN", e.tokens["jack"])
	out, err := runIn(t, "", cfgPath, "login", "--server", e.url)
	require.NoError(t, err)
	require.Equal(t, "Logged in as jack@acme.\n", out)

	t.Setenv("TAMX_TOKEN", "")
	_, err = runIn(t, "", cfgPath, "login", "--server", e.url)
	require.ErrorContains(t, err, "--token")
}
