package cli_test

import (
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

// A harness marker in the real environment must not turn the tests' terminal runs into the agent
// format.
func TestHelpersIgnoreTheRealEnvironment(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	_, err := run(t, meCfg, "send", "--to", "me", "--subject", "hi", "--body", "b")
	require.NoError(t, err)

	out, err := runTerminal(t, meCfg, "inbox")
	require.NoError(t, err)
	require.NotContains(t, out, "[tamx] Subjects below")
	_, _, err = runBoth(t, meCfg, "inbox")
	require.NoError(t, err)
	_, _, code := runWith(t, cli.Deps{ConfigPath: meCfg}, "inbox")
	require.Equal(t, 0, code)
}
