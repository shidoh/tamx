package cli_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/cli"
	"github.com/shidoh/tamx/internal/config"
)

// refusedLogin runs a login that must be refused: it checks that the config file stays
// byte-identical and that the error shows none of the tokens, and returns the error text.
func refusedLogin(t *testing.T, cfgPath string, tokens []string, args ...string) string {
	t.Helper()
	before, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	out, loginErr := run(t, cfgPath, append([]string{"login"}, args...)...)
	require.Error(t, loginErr)
	require.Empty(t, out)
	after, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	require.Equal(t, string(before), string(after), "a refused login changes nothing")
	for _, token := range tokens {
		require.NotContains(t, loginErr.Error(), token)
	}
	return loginErr.Error()
}

// loginAs logs user of e in, under the default account name unless extra says otherwise.
func loginAs(t *testing.T, cfgPath string, e *env, user string, extra ...string) {
	t.Helper()
	args := append([]string{"login", "--server", e.url, "--token", e.tokens[user]}, extra...)
	_, err := run(t, cfgPath, args...)
	require.NoError(t, err)
}

func TestLoginRefusesAnotherUserUnderTheSameName(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, e, "me")

	msg := refusedLogin(t, cfgPath, []string{e.tokens["me"], e.tokens["jack"]},
		"--server", e.url, "--token", e.tokens["jack"], "--inbox-dir", "/x/other", "--default")
	require.Equal(t, "account default is already logged in as me@acme on "+e.url+"; this token is jack@acme. "+
		"Nothing changed: add --replace to replace it (two accounts cannot share a team)", msg)
}

// savedAccounts reads the accounts of the config at cfgPath.
func savedAccounts(t *testing.T, cfgPath string) []config.Account {
	t.Helper()
	got, err := config.Read(cfgPath)
	require.NoError(t, err)
	return got.Accounts
}

func TestLoginReplaceFlagAllowsTheReplacement(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, e, "me")

	loginAs(t, cfgPath, e, "jack", "--replace")

	require.Equal(t, []config.Account{{Name: "default", ServerURL: e.url, Token: e.tokens["jack"], Team: "acme"}},
		savedAccounts(t, cfgPath))
}

// A rotated token is rejected by the server, so nothing tells whose it was: it is replaced.
func TestLoginWithARotatedTokenNeedsNoFlag(t *testing.T) {
	e := newEnv(t)
	adminCfg, _ := e.login(t, "me")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, e, "jack")
	out, err := run(t, adminCfg, "admin", "user", "token", "jack")
	require.NoError(t, err)
	newToken := regexp.MustCompile(`[A-Za-z0-9_-]{43}`).FindString(out)
	require.NotEmpty(t, newToken)
	require.NotEqual(t, e.tokens["jack"], newToken)

	_, err = run(t, cfgPath, "login", "--server", e.url, "--token", newToken)

	require.NoError(t, err)
	require.Equal(t, newToken, savedAccounts(t, cfgPath)[0].Token)
}

func TestLoginRefusesAnotherTeamUnderTheSameName(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, work, "me")
	tokens := []string{work.tokens["me"], home.tokens["me"]}

	msg := refusedLogin(t, cfgPath, tokens, "--server", home.url, "--token", home.tokens["me"])

	require.Equal(t, "account default is already logged in as me@acme on "+work.url+"; this login is me@fam. "+
		"Nothing changed: log in with --account NAME to keep both, or add --replace to drop the old one", msg)

	loginAs(t, cfgPath, home, "me", "--account", "fam")
	require.Len(t, savedAccounts(t, cfgPath), 2, "--account keeps both, as the message says")
}

// recorder serves the same data as e on a second URL and records the Authorization headers it gets.
func recorder(t *testing.T, e *env) (url string, seen *[]string) {
	t.Helper()
	seen = new([]string)
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*seen = append(*seen, r.Header.Get("Authorization"))
		mu.Unlock()
		e.server.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, seen
}

func TestLoginRefusesAMovedServerAndKeepsTheOldTokenFromIt(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, e, "jack")
	movedURL, seen := recorder(t, e)
	tokens := []string{e.tokens["me"], e.tokens["jack"]}

	msg := refusedLogin(t, cfgPath, tokens, "--server", movedURL, "--token", e.tokens["me"])

	require.Equal(t, "account default is already logged in as jack@acme on "+e.url+"; this login is on "+movedURL+". "+
		"Nothing changed: if the server has moved, add --replace (two accounts cannot share a team)", msg)
	require.Equal(t, []string{"Bearer " + e.tokens["me"]}, *seen, "the old token is never sent to the new URL")

	_, err := run(t, cfgPath, "login", "--server", movedURL, "--token", e.tokens["me"], "--replace")
	require.NoError(t, err)
	require.Equal(t, movedURL, savedAccounts(t, cfgPath)[0].ServerURL)
}

// The same user with the same token on another URL is still a moved server: the saved URL changes
// only when asked.
func TestLoginRefusesAMovedServerWithTheSameToken(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, e, "me")
	movedURL, _ := recorder(t, e)

	msg := refusedLogin(t, cfgPath, []string{e.tokens["me"]}, "--server", movedURL, "--token", e.tokens["me"])

	require.Contains(t, msg, "if the server has moved, add --replace")
}

// failingFor serves e, answering status and body to requests made with token.
func failingFor(t *testing.T, e *env, token string, status int, body string) {
	t.Helper()
	inner := e.server.Config.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+token {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	e.url = srv.URL
}

func TestLoginRefusesWhenTheOldTokensOwnerCannotBeAsked(t *testing.T) {
	for name, answer := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"server error":  {http.StatusInternalServerError, `{"error":{"code":"internal","message":"boom"}}`, "the server answered HTTP 500"},
		"proxy's 401":   {http.StatusUnauthorized, "password required", "the server answered HTTP 401"},
		"echoing proxy": {http.StatusBadGateway, "request headers: Authorization: Bearer OLD", "the server answered HTTP 502"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			old := e.tokens["jack"]
			failingFor(t, e, old, answer.status, strings.ReplaceAll(answer.body, "OLD", old))
			cfgPath := filepath.Join(t.TempDir(), "config.toml")
			require.NoError(t, config.Save(cfgPath, config.Client{Accounts: []config.Account{
				{Name: "default", ServerURL: e.url, Token: old, Team: "acme"},
			}}))

			msg := refusedLogin(t, cfgPath, []string{old, e.tokens["me"]}, "--server", e.url, "--token", e.tokens["me"])

			require.Equal(t, "account default is already used for team acme on "+e.url+
				"; cannot tell whether this token is the same user's: "+answer.want+". "+
				"Nothing changed: add --replace to replace the account anyway", msg)
			loginAs(t, cfgPath, e, "me", "--replace")
		})
	}
}

// An old single-account file saves no team: that is not another team.
func TestLoginOverAnAccountSavedWithoutATeam(t *testing.T) {
	legacy := func(t *testing.T, server, token string) string {
		t.Helper()
		cfgPath := filepath.Join(t.TempDir(), "config.toml")
		body := fmt.Sprintf("server_url = %q\ntoken = %q\n", server, token)
		require.NoError(t, os.WriteFile(cfgPath, []byte(body), 0o600))
		return cfgPath
	}

	t.Run("same user, rotated token", func(t *testing.T) {
		e := newEnv(t)
		cfgPath := legacy(t, e.url, "rotated-away")
		loginAs(t, cfgPath, e, "me")
		require.Equal(t, "acme", savedAccounts(t, cfgPath)[0].Team)
	})
	t.Run("same user, same token", func(t *testing.T) {
		e := newEnv(t)
		cfgPath := legacy(t, e.url, e.tokens["me"])
		loginAs(t, cfgPath, e, "me")
	})
	t.Run("another user", func(t *testing.T) {
		e := newEnv(t)
		cfgPath := legacy(t, e.url, e.tokens["jack"])
		msg := refusedLogin(t, cfgPath, []string{e.tokens["me"], e.tokens["jack"]}, "--server", e.url, "--token", e.tokens["me"])
		require.Equal(t, "account default is already logged in as jack@acme on "+e.url+"; this token is me@acme. "+
			"Nothing changed: add --replace to replace it (two accounts cannot share a team)", msg)
	})
	t.Run("another team", func(t *testing.T) {
		work, home := newEnv(t), newEnvTeam(t, "fam")
		cfgPath := legacy(t, work.url, work.tokens["me"])
		msg := refusedLogin(t, cfgPath, []string{work.tokens["me"], home.tokens["me"]}, "--server", home.url, "--token", home.tokens["me"])
		require.Equal(t, "account default is already logged in as me@acme on "+work.url+"; this login is me@fam. "+
			"Nothing changed: log in with --account NAME to keep both, or add --replace to drop the old one", msg)
	})
	t.Run("another server that no longer answers", func(t *testing.T) {
		e := newEnv(t)
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		cfgPath := legacy(t, gone.URL, "old-token")
		msg := refusedLogin(t, cfgPath, []string{"old-token", e.tokens["me"]}, "--server", e.url, "--token", e.tokens["me"])
		require.Equal(t, "account default is already in use on "+gone.URL+"; this login is me@acme on "+e.url+". "+
			"Nothing changed: log in with --account NAME to keep both, or add --replace if the server has moved", msg)
	})
}

// anyHost is an HTTP client that reaches e whatever host a URL names, so that two spellings of one
// server URL, default ports included, can be told apart from two servers.
func anyHost(e *env) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, e.server.Listener.Addr().String())
	}
	return &http.Client{Transport: tr}
}

func TestLoginComparesServerURLsNotSpellings(t *testing.T) {
	for _, tc := range []struct {
		saved, given string
		same         bool
	}{
		{"http://tamx.test", "http://TAMX.Test", true},
		{"http://tamx.test", "http://tamx.test/", true},
		{"http://tamx.test", "http://tamx.test:80", true},
		{"http://tamx.test:80/", "HTTP://tamx.test", true},
		{"http://[fd00::1]:80", "http://[FD00::1]", true},
		{"http://tamx.test", "http://tamx.test:8080", false},
		{"http://tamx.test", "http://tamx.test:443", false},
		{"http://tamx.test", "http://other.test", false},
		{"http://tamx.test", "http://tamx.test/Hub", false},
	} {
		t.Run(tc.saved+" then "+tc.given, func(t *testing.T) {
			e := newEnv(t)
			cfgPath := filepath.Join(t.TempDir(), "config.toml")
			require.NoError(t, config.Save(cfgPath, config.Client{Accounts: []config.Account{
				{Name: "default", ServerURL: tc.saved, Token: e.tokens["me"], Team: "acme"},
			}}))
			deps := cli.Deps{ConfigPath: cfgPath, HTTP: anyHost(e)}

			_, stderr, code := runWith(t, deps, "login", "--server", tc.given, "--token", e.tokens["me"])

			if tc.same {
				require.Zero(t, code, stderr)
				require.Equal(t, tc.given, savedAccounts(t, cfgPath)[0].ServerURL)
				return
			}
			require.NotZero(t, code)
			require.Equal(t, tc.saved, savedAccounts(t, cfgPath)[0].ServerURL)
		})
	}
}

func TestLoginAsksTheOldOwnerTrustingTheSavedCAFile(t *testing.T) {
	e := newEnv(t)
	ca := tlsEnv(t, e)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, e, "me", "--ca-file", ca)

	msg := refusedLogin(t, cfgPath, []string{e.tokens["me"], e.tokens["jack"]}, "--server", e.url, "--token", e.tokens["jack"])

	require.Contains(t, msg, "already logged in as me@acme on "+e.url)
}

func TestLoginReplaceDoesNotAllowTwoAccountsOfOneTeam(t *testing.T) {
	work, home := newEnv(t), newEnvTeam(t, "fam")
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	loginAs(t, cfgPath, work, "me")
	loginAs(t, cfgPath, home, "me", "--account", "home")

	msg := refusedLogin(t, cfgPath, []string{work.tokens["me"], home.tokens["me"]},
		"--server", home.url, "--token", home.tokens["me"], "--replace")

	require.Equal(t, "account home already uses team fam; to update it, run this login with --account home", msg)
}

// The command the refusal names works as written: a rotated token needs no --replace.
func TestLoginUnderAnotherNameNamesTheAccountToRotate(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{Accounts: []config.Account{
		{Name: "work", ServerURL: e.url, Token: "rotated-away", Team: "acme"},
	}}))

	msg := refusedLogin(t, cfgPath, []string{e.tokens["me"], "rotated-away"}, "--server", e.url, "--token", e.tokens["me"])

	require.Equal(t, "account work already uses team acme; to update it, run this login with --account work", msg)
	loginAs(t, cfgPath, e, "me", "--account", "work")
}
