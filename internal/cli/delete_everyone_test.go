package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Deleting for everyone by positions asks first: a position read from a stale or someone else's
// listing must not delete the wrong letter for the whole team.
func TestDeleteForEveryoneByPositionAsks(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	for _, s := range []string{"a", "b"} {
		mustRun(t, meCfg, "send", "--to", "me", "--subject", s, "--body", "x")
	}
	person.mustRun(t, meCfg, "inbox")

	_, _, err := caller{}.run(t, meCfg, "delete", "--everyone", "1")
	require.ErrorContains(t, err, "--yes")
	require.ErrorContains(t, err, "acme#2")
	require.Contains(t, person.mustRun(t, meCfg, "read", "acme#2"), "Subject: b\n", "refused: nothing deleted")

	no := caller{stdin: "n\n", terminal: true}
	out, stderr, err := no.run(t, meCfg, "delete", "--everyone", "1-2")
	require.NoError(t, err)
	require.Contains(t, stderr, "acme#2 (position 1)")
	require.Contains(t, stderr, "acme#1 (position 2)")
	require.Contains(t, stderr, "Delete 2 letters for everyone? [y/N] ")
	require.Equal(t, "Nothing deleted.\n", out)

	yes := caller{stdin: "y\n", terminal: true}
	out, _, err = yes.run(t, meCfg, "delete", "--everyone", "1")
	require.NoError(t, err)
	require.Equal(t, "Deleted 1 letter(s): acme#2.\n", out)

	out, stderr, err = caller{}.run(t, meCfg, "delete", "--everyone", "--yes", "2")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Equal(t, "Deleted 1 letter(s): acme#1.\n", out)
}

func TestDeleteForEveryoneByNumberDoesNotAsk(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	mustRun(t, meCfg, "send", "--to", "me", "--subject", "a", "--body", "x")

	out, stderr, err := caller{}.run(t, meCfg, "delete", "--everyone", "acme#1")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Equal(t, "Deleted 1 letter(s): acme#1.\n", out)
}
