package cli_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
)

func TestLoginSecondAccountAndDefault(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	_, err := run(t, cfgPath, "login", "--server", work.url, "--token", work.tokens["me"], "--account", "work", "--inbox-dir", "/x/inbox")
	require.NoError(t, err)
	out, err := run(t, cfgPath, "login", "--server", home.url, "--token", home.tokens["me"], "--account", "home")
	require.NoError(t, err)
	require.Equal(t, "Logged in as me@fam.\n", out)

	got, err := config.Read(cfgPath)
	require.NoError(t, err)
	require.Equal(t, "work", got.DefaultAccount, "the first account stays the default")
	require.Equal(t, "/x/inbox", got.InboxDir, "a later login keeps inbox_dir")
	require.Equal(t, []config.Account{
		{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
		{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
	}, got.Accounts)

	_, err = run(t, cfgPath, "login", "--server", home.url, "--token", home.tokens["jack"], "--account", "home", "--default", "--replace")
	require.NoError(t, err)
	got, err = config.Read(cfgPath)
	require.NoError(t, err)
	require.Equal(t, "home", got.DefaultAccount)
	require.Len(t, got.Accounts, 2, "login replaces an account of the same name")
	require.Equal(t, home.tokens["jack"], got.Accounts[1].Token)

	_, err = run(t, cfgPath, "login", "--server", home.url, "--token", home.tokens["me"], "--account", "Bad Name")
	require.ErrorContains(t, err, "account name")
}

func TestCLIAccountsSendInboxRead(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	inbox := filepath.Join(t.TempDir(), "inbox")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: inbox, DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
		},
	}))
	jackHome, _ := home.login(t, "jack")

	out, err := run(t, cfgPath, "send", "--to", "jack@fam", "--subject", "hi fam", "--body", "b")
	require.NoError(t, err)
	require.Contains(t, out, "Sent fam#1")
	out, err = run(t, jackHome, "inbox")
	require.NoError(t, err)
	require.Regexp(t, `\nfam#1\s+\S+ \S+ \[info\] me\+cli\.laptop: hi fam`, out)

	_, err = run(t, jackHome, "send", "--to", "me", "--subject", "back", "--body", "b")
	require.NoError(t, err)
	out, err = run(t, cfgPath, "inbox")
	require.NoError(t, err)
	require.Regexp(t, `\nfam#2\s+\S+ \S+ \[info\] jack\+cli\.laptop: back`, out)
	out, err = run(t, cfgPath, "--account", "work", "inbox")
	require.NoError(t, err)
	require.Equal(t, "No messages.\n", out)

	out, err = run(t, cfgPath, "read", "2")
	require.NoError(t, err, "only fam has letter 2")
	require.Contains(t, out, "back")
	out, err = run(t, cfgPath, "read", "fam#2")
	require.NoError(t, err)
	require.Contains(t, out, "back")
	saved, err := filepath.Glob(filepath.Join(inbox, "fam", "*-2-*", "message.md"))
	require.NoError(t, err)
	require.Len(t, saved, 1)

	out, err = run(t, cfgPath, "reply", "--account", "home", "#2", "--body", "ok")
	require.NoError(t, err)
	require.Contains(t, out, "Replied fam#3")

	out, err = run(t, cfgPath, "directory")
	require.NoError(t, err)
	require.Contains(t, out, "Account work (acme):\nUsers:\n  jack\n")
	require.Contains(t, out, "Account home (fam):\nUsers:\n  jack (cli.laptop)\n")

	out, err = run(t, cfgPath, "move", "--to-folder", "Archive", "fam#2")
	require.NoError(t, err)
	require.Equal(t, "Moved 1 message(s) to Archive.\n", out)

	_, err = run(t, cfgPath, "--account", "nope", "inbox")
	require.ErrorContains(t, err, `no account "nope"`)
}

func TestLegacyConfigStillWorks(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	body := fmt.Sprintf("server_url = %q\ntoken = %q\nmachine = \"laptop\"\ninbox_dir = %q\n", e.url, e.tokens["me"], t.TempDir())
	require.NoError(t, os.WriteFile(cfgPath, []byte(body), 0o600))
	out, err := run(t, cfgPath, "send", "--to", "jack@acme", "--subject", "s", "--body", "b")
	require.NoError(t, err)
	require.Contains(t, out, "Sent acme#1")
	raw, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	require.Equal(t, body, string(raw), "the legacy file is not rewritten")
}

func TestLoginRefusesSecondAccountOfSameTeam(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	_, err := run(t, cfgPath, "login", "--server", e.url, "--token", e.tokens["me"], "--account", "work")
	require.NoError(t, err)
	before, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	_, err = run(t, cfgPath, "login", "--server", e.url, "--token", e.tokens["jack"], "--account", "other")
	require.EqualError(t, err, "account work already uses team acme; "+
		"to replace its server or user, run this login with --account work --replace")
	after, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
}

func TestLoginOnLegacyFileFillsTeams(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	legacy := "server_url = \"" + work.url + "\"\ntoken = \"" + work.tokens["me"] + "\"\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(legacy), 0o600))
	_, err := run(t, cfgPath, "login", "--server", home.url, "--token", home.tokens["me"], "--account", "home")
	require.NoError(t, err)
	got, err := config.Read(cfgPath)
	require.NoError(t, err)
	require.Equal(t, []config.Account{
		{Name: "default", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
		{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
	}, got.Accounts)
	require.Equal(t, "default", got.DefaultAccount)
}

func TestLoginRejectsBadTeamFromServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"name":"me","team":"../etc"}`))
	}))
	t.Cleanup(srv.Close)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	_, err := run(t, cfgPath, "login", "--server", srv.URL, "--token", "x")
	require.ErrorContains(t, err, "bad_name")
	_, statErr := os.Stat(cfgPath)
	require.True(t, os.IsNotExist(statErr))
}

// inbox --from over several accounts: an account that does not know the sender has no
// letters from him; only a sender unknown everywhere is an error.
func TestInboxFromNameKnownInOneAccount(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{
		Machine: "laptop", InboxDir: t.TempDir(), DefaultAccount: "work",
		Accounts: []config.Account{
			{Name: "work", ServerURL: work.url, Token: work.tokens["me"], Team: "acme"},
			{Name: "home", ServerURL: home.url, Token: home.tokens["me"], Team: "fam"},
		},
	}))
	_, err := run(t, cfgPath, "--account", "home", "admin", "user", "add", "pete")
	require.NoError(t, err)

	out, err := run(t, cfgPath, "inbox", "--from", "pete")
	require.NoError(t, err)
	require.Equal(t, "No messages.\n", out)

	_, err = run(t, cfgPath, "inbox", "--from", "nobody")
	require.ErrorContains(t, err, "unknown_recipients")
	_, err = run(t, cfgPath, "--account", "work", "inbox", "--from", "pete")
	require.ErrorContains(t, err, "unknown_recipients")
}
