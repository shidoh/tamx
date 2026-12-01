package cli_test

import (
	"bytes"
	"testing"

	"github.com/shidoh/tamx/internal/cli"
	"github.com/stretchr/testify/require"
)

func TestVersionCommand(t *testing.T) {
	var out, errb bytes.Buffer
	cli.Version = "1.2.3"
	root := cli.NewRoot(cli.Deps{Stdout: &out, Stderr: &errb})
	root.SetArgs([]string{"version"})
	require.NoError(t, root.Execute())
	require.Equal(t, "1.2.3\n", out.String())
}
