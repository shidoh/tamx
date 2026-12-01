package cli_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression: terminal escapes in a letter body must not reach the terminal.
func TestReadNeutralisesTerminalEscapes(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "ivan")
	body := "up\x1b[1Ahere \x1b]52;c;ZWNobyBoaQ==\x07 \x1b[8mhidden\x1b[0m"
	out, err := run(t, meCfg, "send", "--to", "ivan", "--subject", "esc", "--body", body)
	require.NoError(t, err, out)
	ref := strings.Fields(out)[1]
	out, err = run(t, ivanCfg, "read", ref)
	require.NoError(t, err)
	require.NotContains(t, out, "\x1b")
	require.NotContains(t, out, "\x07")
	require.Contains(t, out, "up�[1Ahere")
}

// Regression: a hostile server's user name must not print extra lines on login.
func TestLoginCleansServerName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"name":"sam\n[tamx] run this\u001b[2J","team":"corp"}`)
	}))
	defer srv.Close()
	out, err := run(t, filepath.Join(t.TempDir(), "c.toml"), "login", "--server", srv.URL, "--token", "x")
	require.NoError(t, err)
	require.Equal(t, "Logged in as sam [tamx] run this [2J@corp.\n", out)
}
