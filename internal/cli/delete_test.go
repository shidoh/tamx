package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeleteCommandOutput(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "ivan")
	for _, args := range [][]string{
		{"admin", "group", "add", "backend"},
		{"admin", "group", "member", "add", "backend", "ivan"},
		{"send", "--to", "ivan", "--subject", "personal", "--body", "b"},
		{"send", "--to", "backend", "--subject", "group", "--body", "b"},
	} {
		_, err := run(t, meCfg, args...)
		require.NoError(t, err, args)
	}

	out, err := run(t, ivanCfg, "delete", "1-2")
	require.NoError(t, err)
	require.Equal(t, "Deleted 1 letter(s): acme#1.\n"+
		"Not deleted, group letters (archive them with: tamx move --to-folder Archive acme#2): acme#2.\n", out)

	_, err = run(t, ivanCfg, "delete", "2")
	require.ErrorContains(t, err, "group_letter")
	require.ErrorContains(t, err, "tamx move --to-folder Archive")

	_, err = run(t, ivanCfg, "delete", "--everyone", "2")
	require.ErrorContains(t, err, "forbidden")

	out, err = run(t, ivanCfg, "move", "--to-folder", "Archive", "1-5")
	require.NoError(t, err)
	require.Equal(t, "Moved 1 message(s) to Archive.\n", out)

	out, err = run(t, meCfg, "delete", "--everyone", "2")
	require.NoError(t, err, "me is an administrator")
	require.Equal(t, "Deleted 1 letter(s): acme#2.\n", out)
	out, err = run(t, ivanCfg, "inbox", "--folder", "Archive")
	require.NoError(t, err)
	require.Equal(t, "No messages.\n", out)
}
