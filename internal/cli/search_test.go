package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSearchCommand(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "Миграция базы", "--body", "rollout завтра")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "lunch", "--body", "pizza")
	mustRun(t, jackCfg, "move", "--to-folder", "Archive", "#1")

	out := mustRun(t, jackCfg, "search", "МИГРАЦ")
	require.Contains(t, out, `Search "МИГРАЦ": 1 letter, 1 unread (newest first)`)
	require.Contains(t, out, "Миграция базы", "found in Archive: the search covers every folder")
	require.NotContains(t, out, "lunch")

	out = mustRun(t, jackCfg, "search", "rollout", "--folder", "Inbox")
	require.Equal(t, "No messages.\n", out)

	_, err := run(t, jackCfg, "search", "db")
	require.ErrorContains(t, err, "at least 3 characters")
	_, err = run(t, jackCfg, "search")
	require.Error(t, err)
}
