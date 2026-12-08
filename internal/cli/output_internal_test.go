package cli

import (
	"bytes"
	"os"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// modeOf is the output mode of a command run with env, plain and a stdout that is a terminal
// when term.
func modeOf(t *testing.T, term, plain bool, env map[string]string) outputMode {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.Flags().Bool(plainFlag, false, "")
	if plain {
		require.NoError(t, cmd.Flags().Set(plainFlag, "true"))
	}
	d := Deps{Stdout: &bytes.Buffer{}, Getenv: func(k string) string { return env[k] }}
	if term {
		d.StdoutIsTerminal = func() bool { return true }
	}
	return d.outputMode(cmd)
}

func TestOutputModeAgentWhenStdoutIsNotATerminal(t *testing.T) {
	m := modeOf(t, false, false, nil)
	require.False(t, m.Human)
	require.Equal(t, colorprofile.NoTTY, m.profile)
}

func TestOutputModeHumanOnTerminal(t *testing.T) {
	require.True(t, modeOf(t, true, false, nil).Human)
}

func TestOutputModePlainFlagAndEnv(t *testing.T) {
	require.False(t, modeOf(t, true, true, nil).Human, "--plain")
	require.False(t, modeOf(t, true, false, map[string]string{plainEnv: "1"}).Human, "TAMX_PLAIN=1")
	require.True(t, modeOf(t, true, false, map[string]string{plainEnv: "0"}).Human, "TAMX_PLAIN=0")
}

func TestNoColorKeepsLayoutWithoutColour(t *testing.T) {
	m := modeOf(t, true, false, map[string]string{"NO_COLOR": "1"})
	require.True(t, m.Human)
	require.Equal(t, colorprofile.Ascii, m.profile)

	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	require.NoError(t, m.print(cmd, m.Styles.Outgoing.Render("you → jack")))
	require.NotContains(t, out.String(), "\x1b[36m", "no colour")
	require.Equal(t, "you → jack\n", ansi.Strip(out.String()))
}

// A Stdout that is not a file is never a terminal, so tests and pipes get the agent format.
func TestStdoutIsTerminalNeedsAFile(t *testing.T) {
	require.False(t, Deps{Stdout: &bytes.Buffer{}}.stdoutIsTerminal())
	f, err := os.CreateTemp(t.TempDir(), "out")
	require.NoError(t, err)
	defer f.Close()
	require.False(t, Deps{Stdout: f}.stdoutIsTerminal(), "a regular file is not a terminal")
}

// A known agent harness gets the agent format even when it runs commands in a pseudo-terminal.
func TestOutputModeAgentHarnessIsPlain(t *testing.T) {
	require.False(t, modeOf(t, true, false, map[string]string{"CLAUDECODE": "1"}).Human)
	require.False(t, modeOf(t, true, false, map[string]string{"HERMES_SESSION_ID": "x"}).Human)
}
