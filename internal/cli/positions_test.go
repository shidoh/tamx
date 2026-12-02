package cli_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
)

// The inbox numbers its lines by position, without letter numbers, and the commands take those
// positions from the last listing: mail that arrives later does not shift them.
func TestCommandsTakePositionsOfTheLastList(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "jack")
	for _, s := range []string{"a", "b", "c"} {
		mustRun(t, meCfg, "send", "--to", "jack", "--subject", s, "--body", "body "+s)
	}

	out := mustRun(t, ivanCfg, "inbox")
	require.NotContains(t, out, "acme#")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	require.Len(t, lines, 5)
	require.Regexp(t, `^1  \d{4}-\d\d-\d\d \d\d:\d\d \[info\] me\+cli\.laptop: c \(0 files\) \*$`, lines[2])
	require.Regexp(t, `^3  .*: a \(0 files\) \*$`, lines[4])

	require.Equal(t, "No messages.\n", mustRun(t, meCfg, "inbox"), "another user's listing is kept apart")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "d", "--body", "late")

	out = mustRun(t, ivanCfg, "read", "3")
	require.Contains(t, out, "Subject: a\n")
	require.Contains(t, out, "Ref: acme#1\n")

	require.Equal(t, "Deleted 1 letter(s): acme#3.\n", mustRun(t, ivanCfg, "delete", "1"), "position 1 is still c, not the later d")
	require.Contains(t, mustRun(t, ivanCfg, "reply", "2", "--body", "ok"), "Replied acme#5")
	require.Equal(t, "Moved 2 message(s) to Archive.\n", mustRun(t, ivanCfg, "move", "--to-folder", "Archive", "2-3"))

	out = mustRun(t, ivanCfg, "inbox")
	require.Contains(t, out, ": d (0 files)")
	require.NotContains(t, out, ": a (0 files)")
	require.Contains(t, mustRun(t, meCfg, "inbox"), "Re: b")
}

func TestPositionsNeedAList(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "s", "--body", "b")

	_, err := run(t, ivanCfg, "read", "1")
	require.ErrorContains(t, err, "run tamx inbox first")
	require.Contains(t, mustRun(t, ivanCfg, "read", "acme#1"), "Subject: s\n", "letter numbers work without a list")
	require.Contains(t, mustRun(t, ivanCfg, "read", "#1"), "Subject: s\n", "so does a bare letter number with one account")

	mustRun(t, ivanCfg, "inbox")
	for _, args := range [][]string{{"read", "2"}, {"delete", "1-2"}, {"move", "--to-folder", "Archive", "0"}} {
		_, err = run(t, ivanCfg, args...)
		require.Error(t, err, args)
		require.Contains(t, err.Error(), "position", args)
	}
	_, err = run(t, ivanCfg, "read", "1-1")
	require.ErrorContains(t, err, "one letter")
	_, err = run(t, ivanCfg, "delete", "2-1")
	require.ErrorContains(t, err, "bad position range")
}

// A range of positions can name more letters than one request may carry ranges: the CLI splits it.
func TestDeleteLongPositionRange(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "jack")
	const n = 105
	for i := 0; i < n; i++ {
		mustRun(t, meCfg, "send", "--to", "jack", "--subject", fmt.Sprint(i), "--body", "b")
	}
	mustRun(t, ivanCfg, "inbox", "--limit", "200")
	out := mustRun(t, ivanCfg, "delete", fmt.Sprintf("1-%d", n))
	require.True(t, strings.HasPrefix(out, fmt.Sprintf("Deleted %d letter(s): ", n)), out)
	require.Equal(t, "No messages.\n", mustRun(t, ivanCfg, "inbox"))
}

// With several accounts the positions run across them, so no letter needs its team spelled out.
func TestPositionsAcrossAccounts(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(), DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
		},
	}))
	ivanWork, _ := work.login(t, "jack")
	ivanHome, _ := home.login(t, "jack")
	mustRun(t, ivanWork, "send", "--to", "me", "--subject", "from work", "--body", "w")
	mustRun(t, ivanHome, "send", "--to", "me", "--subject", "from home", "--body", "h")

	out := mustRun(t, cfgPath, "inbox")
	require.Regexp(t, `\n1  .*: from home .*\n2  .*: from work `, out)
	require.Contains(t, mustRun(t, cfgPath, "read", "2"), "Ref: acme#1\n")
	_, err := run(t, cfgPath, "--account", "work", "read", "1")
	require.ErrorContains(t, err, "the listed letter fam#1 is of account home, not of --account work")
	require.Equal(t, "Deleted 2 letter(s): fam#1, acme#1.\n", mustRun(t, cfgPath, "delete", "1-2"))
}

// Live QA finding: checking for unread mail and finding none must not wipe the numbers of the
// list shown before; a person then answers the letter they saw first.
func TestEmptyListingKeepsThePositions(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "question", "--body", "b", "--kind", "request")
	mustRun(t, ivanCfg, "inbox")
	mustRun(t, ivanCfg, "read", "1")
	require.Equal(t, "No messages.\n", mustRun(t, ivanCfg, "inbox", "--unread"))
	require.Contains(t, mustRun(t, ivanCfg, "reply", "1", "--body", "answer"), "Replied acme#2")
}

// --thread of rules, mute and ignore takes a position like every other letter argument.
func TestThreadTakesAPosition(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	ivanCfg, _ := e.login(t, "jack")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "noisy", "--body", "b")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "other", "--body", "b")
	mustRun(t, ivanCfg, "inbox")
	require.Equal(t, "Added rule 1.\n", mustRun(t, ivanCfg, "mute", "--thread", "2"))
	require.Equal(t, "Added rule 2.\n", mustRun(t, ivanCfg, "rules", "add", "--thread", "1", "--folder", "Other"))
	out := mustRun(t, ivanCfg, "rules", "list")
	require.Contains(t, out, "1. if thread=1 → Muted")
	require.Contains(t, out, "2. if thread=2 → Other")
}

// Pre-publication review: Sent lists the letters you wrote, which are the recipients' copies: a
// position from a Sent listing must not end in a bare not_found for delete or move.
func TestSentPositionsExplainWhyTheyCannotBeMoved(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	mustRun(t, meCfg, "send", "--to", "jack", "--subject", "sent one", "--body", "b")
	require.Contains(t, mustRun(t, meCfg, "inbox", "--folder", "Sent"), ": sent one (")
	require.Contains(t, mustRun(t, meCfg, "read", "1"), "Subject: sent one\n", "reading a sent letter works")
	for _, args := range [][]string{{"delete", "1"}, {"move", "--to-folder", "Archive", "1"}} {
		_, err := run(t, meCfg, args...)
		require.Error(t, err, args)
		require.Contains(t, err.Error(), "the last list is your Sent folder", args)
	}
	require.Equal(t, "Deleted 1 letter(s): acme#1.\n", mustRun(t, meCfg, "delete", "--everyone", "--yes", "1"),
		"an administrator still deletes a sent letter for everyone")
}

// Pre-publication review: move across accounts that fails on a later account must say what the
// earlier ones already moved, as delete does.
func TestMoveReportsPartialFailure(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(), DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
		},
	}))
	ivanWork, _ := work.login(t, "jack")
	mustRun(t, ivanWork, "send", "--to", "me", "--subject", "s", "--body", "b")

	_, err := run(t, cfgPath, "move", "--to-folder", "Archive", "acme#1", "fam#99")
	require.ErrorContains(t, err, "not_found")
	require.ErrorContains(t, err, "Before that: moved 1 message(s) to Archive.")
}
