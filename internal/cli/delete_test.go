package cli_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
)

func TestDeleteCommandOutput(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	for _, args := range [][]string{
		{"admin", "group", "add", "backend"},
		{"admin", "group", "member", "add", "backend", "jack"},
		{"send", "--to", "jack", "--subject", "personal", "--body", "b"},
		{"send", "--to", "backend", "--subject", "group", "--body", "b"},
	} {
		_, err := run(t, meCfg, args...)
		require.NoError(t, err, args)
	}

	out, err := run(t, jackCfg, "inbox")
	require.NoError(t, err)
	require.Regexp(t, `\nacme#2\s.* to backend: group .*\nacme#1\s.*: personal `, out, "newest first")

	out, err = run(t, jackCfg, "delete", "1-2")
	require.NoError(t, err)
	require.Equal(t, "Deleted 1 letter(s): acme#1.\n"+
		"Not deleted, group letters (archive them with: tamx move --to-folder Archive acme#2): acme#2.\n", out)

	_, err = run(t, jackCfg, "delete", "2")
	require.ErrorContains(t, err, "group_letter")
	require.ErrorContains(t, err, "tamx move --to-folder Archive")

	_, err = run(t, jackCfg, "delete", "--everyone", "--yes", "2")
	require.ErrorContains(t, err, "forbidden")

	out, err = run(t, jackCfg, "move", "--to-folder", "Archive", "1-2")
	require.NoError(t, err)
	require.Equal(t, "Moved 1 message(s) to Archive.\n", out)

	out, err = run(t, meCfg, "delete", "--everyone", "acme#2")
	require.NoError(t, err, "me is an administrator")
	require.Equal(t, "Deleted 1 letter(s): acme#2.\n", out)
	out, err = run(t, jackCfg, "inbox", "--folder", "Archive")
	require.NoError(t, err)
	require.Equal(t, "No messages.\n", out)
}

// Review finding: deleting across accounts that fails on a later account must still say what
// was already deleted on the earlier ones: deleting cannot be undone.
func TestDeleteReportsPartialFailure(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(), DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
		},
	}))
	jackWork, _ := work.login(t, "jack")
	_, err := run(t, jackWork, "send", "--to", "me", "--subject", "s", "--body", "b")
	require.NoError(t, err)

	_, err = run(t, cfgPath, "delete", "acme#1", "fam#99")
	require.ErrorContains(t, err, "not_found")
	require.ErrorContains(t, err, "Deleted 1 letter(s): acme#1.")
}
