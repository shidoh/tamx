package cli_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
)

// threeLetters: me sends jack "a", "b", "c" (acme#1..3). It returns jack's config.
func threeLetters(t *testing.T) string {
	t.Helper()
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	for _, s := range []string{"a", "b", "c"} {
		mustRun(t, meCfg, "send", "--to", "jack", "--subject", s, "--body", "body "+s)
	}
	return jackCfg
}

// A letter is its number, whatever was listed before: no listing is needed, none is remembered.
func TestCommandsTakeLetterNumbers(t *testing.T) {
	jackCfg := threeLetters(t)

	require.Contains(t, mustRun(t, jackCfg, "read", "2"), "body b")
	require.Contains(t, mustRun(t, jackCfg, "read", "acme#3"), "body c")
	mustRun(t, jackCfg, "inbox")
	require.Contains(t, mustRun(t, jackCfg, "read", "1"), "body a", "1 is letter 1, not the first row of the inbox")
	require.Contains(t, mustRun(t, jackCfg, "move", "--to-folder", "Archive", "1-2"), "Moved 2 message(s)")
	require.Contains(t, mustRun(t, jackCfg, "inbox", "--folder", "Archive"), "acme#2")
}

// Agents and people get the same numbers: the CLI's agent listing is the MCP one.
func TestAgentInboxShowsLetterNumbers(t *testing.T) {
	jackCfg := threeLetters(t)

	out := mustRun(t, jackCfg, "inbox")

	require.Contains(t, out, "\nacme#3 ")
	require.Contains(t, out, "\nacme#1 ")
}

// threads shows each thread by a letter number that thread opens, and thread shows the numbers
// read takes.
func TestThreadsShowNumbersThreadAndReadTake(t *testing.T) {
	jackCfg := planThread(t)

	out, err := runTerminal(t, jackCfg, "threads")
	require.NoError(t, err)
	require.Contains(t, lineContaining(t, out, "plan"), " 1  ", "the plan thread is opened by its first letter, acme#1")

	out, err = runTerminal(t, jackCfg, "thread", "1")
	require.NoError(t, err)
	second := lineContaining(t, out, " 2  Dec")
	require.Contains(t, second, "answers 1")
	require.Contains(t, mustRun(t, jackCfg, "read", "2"), "ok one")
}

// twoAccounts is a config with account work (team acme) and home (team fam), both of user me.
func twoAccounts(t *testing.T) (cfgPath string, work, home *env) {
	t.Helper()
	work, home = newEnv(t), newEnvTeam(t, "fam")
	cfgPath = filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(), DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
		},
	}))
	return cfgPath, work, home
}

// With several accounts a bare number is the letter of the one account that has it; when more
// than one has it, the error names the numbers to write.
func TestBareNumberAcrossAccounts(t *testing.T) {
	cfgPath, work, home := twoAccounts(t)
	jackWork, _ := work.login(t, "jack")
	mustRun(t, jackWork, "send", "--to", "me", "--subject", "from work", "--body", "work body")

	require.Contains(t, mustRun(t, cfgPath, "read", "1"), "work body")

	jackHome, _ := home.login(t, "jack")
	mustRun(t, jackHome, "send", "--to", "me", "--subject", "from home", "--body", "home body")
	_, err := run(t, cfgPath, "read", "1")
	require.ErrorContains(t, err, "acme#1")
	require.ErrorContains(t, err, "fam#1")

	_, err = run(t, cfgPath, "read", "7")
	require.ErrorContains(t, err, "no letter 7")

	_, err = run(t, cfgPath, "move", "--to-folder", "Archive", "1-3")
	require.ErrorContains(t, err, "acme#1-3")
}

// Several accounts: listings show the full number, so what is shown can be typed back.
func TestListingsShowFullNumbersWithSeveralAccounts(t *testing.T) {
	cfgPath, work, _ := twoAccounts(t)
	jackWork, _ := work.login(t, "jack")
	mustRun(t, jackWork, "send", "--to", "me", "--subject", "hello", "--body", "b")

	out, err := runTerminal(t, cfgPath, "inbox")
	require.NoError(t, err)
	require.Contains(t, lineContaining(t, out, "hello"), "acme#1")
	out, err = runTerminal(t, cfgPath, "threads")
	require.NoError(t, err)
	require.Contains(t, lineContaining(t, out, "hello"), "acme#1")
}

func TestDeleteLongRange(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	const n = 105
	for i := 0; i < n; i++ {
		mustRun(t, meCfg, "send", "--to", "jack", "--subject", fmt.Sprint(i), "--body", "b")
	}
	out := mustRun(t, jackCfg, "delete", fmt.Sprintf("1-%d", n))
	require.True(t, strings.HasPrefix(out, fmt.Sprintf("Deleted %d letter(s): ", n)), out)
	require.Equal(t, "No messages.\n", mustRun(t, jackCfg, "inbox"))
}

// An account whose server does not answer is not taken as "has no such letter": a bare number
// could otherwise act on the other account's letter of that number.
func TestBareNumberRefusesWhenAnAccountDoesNotAnswer(t *testing.T) {
	work := newEnv(t)
	down := httptest.NewServer(http.NotFoundHandler())
	downURL := down.URL
	down.Close() // a closed port: connection refused
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(), DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: downURL, Token: "x", Team: "fam"},
		},
	}))
	jackWork, _ := work.login(t, "jack")
	mustRun(t, jackWork, "send", "--to", "me", "--subject", "x", "--body", "work body")

	_, err := run(t, cfgPath, "delete", "1")

	require.ErrorContains(t, err, "home")
	require.ErrorContains(t, err, "acme#1")
	require.ErrorContains(t, err, "fam#1")
	require.Contains(t, mustRun(t, cfgPath, "read", "acme#1"), "work body", "nothing was deleted")
}

// --account picks the account of a bare number; the thread commands and rules take numbers too.
func TestBareNumberWithAccountAndThreadCommands(t *testing.T) {
	cfgPath, work, home := twoAccounts(t)
	jackWork, _ := work.login(t, "jack")
	jackHome, _ := home.login(t, "jack")
	mustRun(t, jackWork, "send", "--to", "me", "--subject", "work", "--body", "work body", "--kind", "request")
	mustRun(t, jackHome, "send", "--to", "me", "--subject", "home", "--body", "home body")

	require.Contains(t, mustRun(t, cfgPath, "--account", "home", "read", "1"), "home body")
	require.Contains(t, mustRun(t, cfgPath, "--account", "work", "take", "1"), "acme#1")
	mustRun(t, cfgPath, "--account", "work", "rules", "add", "--thread", "1", "--folder", "Later")
	_, err := run(t, cfgPath, "close", "1")
	require.ErrorContains(t, err, "acme#1 or fam#1")
}
