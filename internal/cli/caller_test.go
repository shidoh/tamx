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
