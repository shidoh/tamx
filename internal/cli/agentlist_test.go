package cli_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
)

// caller is how a command is run: who runs it (the environment it sees) and from where (stdin).
type caller struct {
	env      map[string]string
	stdin    string
	terminal bool
}

var (
	person = caller{terminal: true}
	claude = caller{env: map[string]string{"CLAUDECODE": "1"}}
)

func (c caller) run(t *testing.T, cfgPath string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	root := cli.NewRoot(cli.Deps{
		Stdin: strings.NewReader(c.stdin), Stdout: &out, Stderr: &errb, ConfigPath: cfgPath, HTTP: http.DefaultClient,
		Getenv:          func(k string) string { return c.env[k] },
		StdinIsTerminal: func() bool { return c.terminal },
	})
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), errb.String(), err
}

func (c caller) mustRun(t *testing.T, cfgPath string, args ...string) string {
	t.Helper()
	out, _, err := c.run(t, cfgPath, args...)
	require.NoError(t, err, args)
	return out
}

// An agent that runs the CLI on the person's machine numbers its own listing: the person's
// positions keep pointing at the letters the person saw.
func TestAgentListingKeepsThePersonsPositions(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	for _, s := range []string{"a", "b"} {
		mustRun(t, meCfg, "send", "--to", "jack", "--subject", s, "--body", "body "+s)
	}

	person.mustRun(t, jackCfg, "inbox")
	_, _, err := claude.run(t, jackCfg, "read", "1")
	require.ErrorContains(t, err, "run tamx inbox first", "the agent has no listing of its own yet")

	claude.mustRun(t, jackCfg, "inbox", "--folder", "Sent")
	mustRun(t, jackCfg, "send", "--to", "me", "--subject", "mine", "--body", "x")
	require.Contains(t, claude.mustRun(t, jackCfg, "inbox", "--folder", "Sent"), ": mine (0 files)")

	require.Contains(t, person.mustRun(t, jackCfg, "read", "1"), "Subject: b\n", "the person's position 1 is still b")
	require.Contains(t, claude.mustRun(t, jackCfg, "read", "1"), "Subject: mine\n")

	pete := caller{env: map[string]string{"CLAUDECODE": "1", "TAMX_LIST_ID": "pete"}}
	pete.mustRun(t, jackCfg, "inbox")
	require.Contains(t, pete.mustRun(t, jackCfg, "read", "2"), "Subject: a\n")

	_, _, err = caller{env: map[string]string{"TAMX_LIST_ID": "../x"}}.run(t, jackCfg, "inbox")
	require.ErrorContains(t, err, "TAMX_LIST_ID")
}
