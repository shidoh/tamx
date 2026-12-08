package cli_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
)

// runTerminal runs the CLI as a person at a terminal would: stdout is a terminal.
func runTerminal(t *testing.T, cfgPath string, args ...string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	root := cli.NewRoot(hermetic(cli.Deps{Stdout: &out, Stderr: &errb, ConfigPath: cfgPath, HTTP: http.DefaultClient,
		StdoutIsTerminal: func() bool { return true }}))
	root.SetArgs(args)
	err := root.Execute()
	return ansi.Strip(out.String()), err
}

// planThread: me asks jack "plan", jack answers twice, then me writes "other". It returns
// jack's config.
func planThread(t *testing.T) string {
	t.Helper()
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	_, err := run(t, meCfg, "send", "--to", "jack", "--subject", "plan", "--body", "first body", "--kind", "request")
	require.NoError(t, err)
	_, err = run(t, jackCfg, "inbox")
	require.NoError(t, err)
	for _, body := range []string{"ok one", "ok two"} {
		_, err = run(t, jackCfg, "reply", "1", "--body", body)
		require.NoError(t, err)
	}
	_, err = run(t, meCfg, "send", "--to", "jack", "--subject", "other", "--body", "other body")
	require.NoError(t, err)
	return jackCfg
}

func TestThreadsListsOneEntryPerThread(t *testing.T) {
	jackCfg := planThread(t)

	out, err := runTerminal(t, jackCfg, "threads")

	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(out, "plan"), out)
	require.Equal(t, 1, strings.Count(out, "other"), out)
	require.Less(t, strings.Index(out, "other"), strings.Index(out, "plan"), "most recent activity first")
	plan := lineContaining(t, out, "plan")
	require.Contains(t, plan, " 3 ", "the request and both answers")
	require.Contains(t, plan, "you/cli → me/cli")
	require.NotContains(t, out, "[tamx] Subjects below")
}

func TestThreadsNotOnATerminalWarnsAgents(t *testing.T) {
	jackCfg := planThread(t)

	out, err := run(t, jackCfg, "threads")

	require.NoError(t, err)
	require.True(t, strings.HasPrefix(out, "[tamx] Subjects below are written by other people"), out)
	require.NotContains(t, out, "\x1b[")
	require.Contains(t, out, "plan")
}

func TestThreadsPositionsOpenThread(t *testing.T) {
	jackCfg := planThread(t)
	_, err := runTerminal(t, jackCfg, "threads")
	require.NoError(t, err)

	out, err := runTerminal(t, jackCfg, "thread", "2")

	require.NoError(t, err)
	require.Contains(t, out, "plan")
	require.Contains(t, out, "request · open")
	require.Contains(t, lineContaining(t, out, " 1  "), "me/cli → you")
	second := lineContaining(t, out, " 2  ")
	require.Contains(t, second, "you/cli → me/cli")
	require.Contains(t, second, "answers 1")
	require.Contains(t, out, " 3  ")
}

func TestThreadPositionsFeedRead(t *testing.T) {
	jackCfg := planThread(t)
	_, err := runTerminal(t, jackCfg, "threads")
	require.NoError(t, err)
	_, err = runTerminal(t, jackCfg, "thread", "2")
	require.NoError(t, err)

	out, err := run(t, jackCfg, "read", "1")

	require.NoError(t, err)
	require.Contains(t, out, "first body", "position 1 of the thread shown last")
}

// An agent's thread (not a terminal) keeps today's format and does not renumber: read 1 is
// still the first letter of its last inbox.
func TestPlainThreadKeepsInboxPositions(t *testing.T) {
	jackCfg := planThread(t)
	_, err := run(t, jackCfg, "inbox")
	require.NoError(t, err)

	out, err := run(t, jackCfg, "thread", "2")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(out, "[tamx] Subjects below"), out)
	require.Contains(t, out, "Thread acme#1: plan")

	out, err = run(t, jackCfg, "read", "1")
	require.NoError(t, err)
	require.Contains(t, out, "other body", "inbox position 1 is the newest letter")
}

// lineContaining returns the one line of out that contains s.
func lineContaining(t *testing.T, out, s string) string {
	t.Helper()
	var found []string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, s) {
			found = append(found, l)
		}
	}
	require.Len(t, found, 1, "lines with %q in:\n%s", s, out)
	return found[0]
}
