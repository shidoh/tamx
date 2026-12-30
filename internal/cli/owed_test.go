package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOwedListsRequestsToAnswerWithTheirWait(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "need a db", "--body", "b", "--kind", "request")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "fyi", "--body", "b")
	mustRun(t, jackCfg, "move", "--to-folder", "Archive", "1")

	out := mustRun(t, jackCfg, "owed")
	require.Contains(t, out, "Owed: 1 letter, 1 unread (newest first)")
	require.Regexp(t, `acme#1 .* me\+cli\.laptop: need a db \(0 files\) \*, waiting 1m\n`, out)
	require.NotContains(t, out, "fyi", "info letters ask for nothing")
	require.Equal(t, out, mustRun(t, jackCfg, "inbox", "--owed"))
	person, err := runTerminal(t, jackCfg, "owed")
	require.NoError(t, err)
	require.Equal(t, out, person, "a person sees the wait too, as in pending")
	require.Equal(t, "No messages.\n", mustRun(t, meCfg, "owed"))

	_, err = run(t, jackCfg, "inbox", "--owed", "--awaiting")
	require.ErrorContains(t, err, "awaiting")
	_, err = run(t, jackCfg, "owed", "--limit", "0")
	require.ErrorContains(t, err, "--limit must be 1..200")

	mustRun(t, jackCfg, "reply", "1", "--body", "done")
	require.Equal(t, "No messages.\n", mustRun(t, jackCfg, "owed"))
}

func TestReplyKindRequestAsks(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "need a db", "--body", "b", "--kind", "request")

	_, err := run(t, jackCfg, "reply", "1", "--body", "which one?", "--kind", "question")
	require.ErrorContains(t, err, `--kind must be "request" or "info"`)
	mustRun(t, jackCfg, "reply", "1", "--body", "which one?", "--kind", "request")

	require.Contains(t, mustRun(t, jackCfg, "pending"), "acme#2 ")
	require.Contains(t, mustRun(t, meCfg, "owed"), "acme#2 ")
	require.Equal(t, "No messages.\n", mustRun(t, meCfg, "pending"))
	require.Equal(t, "No messages.\n", mustRun(t, jackCfg, "owed"))
}
