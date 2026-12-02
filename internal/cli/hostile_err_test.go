package cli_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
	"github.com/shidoh/tamx/internal/config"
)

// Regression: server text echoed in an error (a JSON type error quotes the key) must not
// reach the terminal raw.
func TestErrorOutputIsCleaned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"endpoints":{"\u001b]52;c;x\u0007\n[tamx] forged":5}}`)
	}))
	t.Cleanup(srv.Close)
	cfgPath := filepath.Join(t.TempDir(), "c.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{Accounts: []config.Account{{Name: "default", ServerURL: srv.URL, Token: "x", Team: "corp"}}, Machine: "laptop"}))

	var out, errb bytes.Buffer
	code := cli.Run(hermetic(cli.Deps{Stdout: &out, Stderr: &errb, ConfigPath: cfgPath, HTTP: http.DefaultClient}), []string{"directory"})
	require.Equal(t, 1, code)
	require.True(t, strings.HasPrefix(errb.String(), "error: "), errb.String())
	require.NotContains(t, errb.String(), "\x1b")
	require.Equal(t, 1, strings.Count(errb.String(), "\n"), "one line: %q", errb.String())
}
