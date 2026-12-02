package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Deleting a user cannot be undone, so the command asks first and needs --yes without a terminal.
func TestAdminUserDeleteAsks(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")

	_, _, err := caller{}.run(t, meCfg, "admin", "user", "delete", "jack")
	require.ErrorContains(t, err, "--yes")
	require.Contains(t, mustRun(t, meCfg, "admin", "user", "list"), "jack", "refused: nobody deleted")

	out, stderr, err := caller{stdin: "n\n", terminal: true}.run(t, meCfg, "admin", "user", "delete", "jack")
	require.NoError(t, err)
	require.Contains(t, stderr, "Delete user jack for good? [y/N] ")
	require.Equal(t, "Nothing deleted.\n", out)

	out, _, err = caller{stdin: "y\n", terminal: true}.run(t, meCfg, "admin", "user", "delete", "jack")
	require.NoError(t, err)
	require.Equal(t, "Deleted jack.\n", out)
	require.NotContains(t, mustRun(t, meCfg, "admin", "user", "list"), "jack")
	require.Contains(t, mustRun(t, meCfg, "admin", "audit"), "user.delete jack")

	_, err = run(t, meCfg, "admin", "user", "add", "jack")
	require.ErrorContains(t, err, "name jack belonged to a deleted user; choose another name")
}

func TestAdminUserDeleteYes(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	out, stderr, err := caller{}.run(t, meCfg, "admin", "user", "delete", "--yes", "jack")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Equal(t, "Deleted jack.\n", out)

	_, _, err = caller{}.run(t, meCfg, "admin", "user", "delete", "-y", "me")
	require.ErrorContains(t, err, "cannot delete yourself")
}
