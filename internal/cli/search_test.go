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

func TestPendingListsUnansweredRequestsWithTheirWait(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "need a db", "--body", "b", "--kind", "request")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "fyi", "--body", "b")

	out := mustRun(t, meCfg, "pending")
	require.Contains(t, out, "Awaiting: 1 letter")
	require.Regexp(t, `need a db \(0 files\), waiting 1m\n`, out)
	require.NotContains(t, out, "fyi", "info letters await nothing")

	mustRun(t, jackCfg, "reply", "#1", "--body", "done")
	require.Equal(t, "No messages.\n", mustRun(t, meCfg, "pending"))
}

func TestCloseAndReopenCommands(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "need a db", "--body", "b", "--kind", "request")

	require.Contains(t, mustRun(t, jackCfg, "close", "#1", "--note", "done"), "Closed thread acme#1.")
	require.Contains(t, mustRun(t, jackCfg, "inbox"), "[request] [closed] me")
	require.Equal(t, "No messages.\n", mustRun(t, jackCfg, "inbox", "--open"))
	require.Contains(t, mustRun(t, jackCfg, "read", "#1"), "[tamx] Thread closed by jack")
	require.Contains(t, mustRun(t, jackCfg, "reopen", "#1"), "Reopened thread acme#1.")
	require.NotContains(t, mustRun(t, jackCfg, "inbox"), "[closed]")
}

func TestTakeAndDropCommands(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "need a db", "--body", "b", "--kind", "request")

	require.Equal(t, "Took thread acme#1 as jack+cli.laptop.\n", mustRun(t, jackCfg, "take", "#1", "--note", "on it"))
	_, err := run(t, meCfg, "take", "#1")
	require.ErrorContains(t, err, "jack+cli.laptop took it at")
	require.Contains(t, mustRun(t, meCfg, "inbox", "--folder", "Sent"), "[taken: jack+cli.laptop]")
	require.Contains(t, mustRun(t, meCfg, "read", "#1"), "[tamx] Taken by jack+cli.laptop")
	require.Equal(t, "Took thread acme#1 as me+cli.laptop. Taken over from jack+cli.laptop.\n", mustRun(t, meCfg, "take", "#1", "--force"))
	require.Equal(t, "Dropped thread acme#1.\n", mustRun(t, meCfg, "drop", "#1"))
}
