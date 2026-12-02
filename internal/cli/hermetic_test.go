package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
)

// noEnv is the environment CLI tests run in unless a test sets its own: no agent harness markers
// and no TAMX_LIST_ID, so a run from inside an agent harness takes the same path as CI.
func noEnv(string) string { return "" }

// hermetic fills the Deps fields that would otherwise read the real environment or terminal.
func hermetic(d cli.Deps) cli.Deps {
	if d.Getenv == nil {
		d.Getenv = noEnv
	}
	if d.StdinIsTerminal == nil {
		d.StdinIsTerminal = func() bool { return false }
	}
	return d
}

// A harness marker in the real environment must not move the tests onto an agent's listing.
func TestHelpersIgnoreTheRealEnvironment(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("TAMX_LIST_ID", "pete")
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	_, err := run(t, meCfg, "send", "--to", "me", "--subject", "hi", "--body", "b")
	require.NoError(t, err)

	_, err = run(t, meCfg, "inbox")
	require.NoError(t, err)
	_, _, err = runBoth(t, meCfg, "inbox")
	require.NoError(t, err)
	_, _, code := runWith(t, cli.Deps{ConfigPath: meCfg}, "inbox")
	require.Equal(t, 0, code)

	_, err = os.Stat(meCfg + ".last-list.json")
	require.NoError(t, err, "the person's listing is used")
	agents, err := filepath.Glob(meCfg + ".last-list.*.json")
	require.NoError(t, err)
	require.Empty(t, agents)
}
