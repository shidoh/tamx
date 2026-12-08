package cli_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
)

func TestHumanInboxColumns(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	jackCfg, _ := e.login(t, "jack")
	for _, subject := range []string{"first", "second"} {
		_, err := run(t, meCfg, "send", "--to", "jack", "--subject", subject, "--body", "b")
		require.NoError(t, err)
	}

	out, err := runTerminal(t, jackCfg, "inbox")

	require.NoError(t, err)
	require.NotContains(t, out, "[tamx] Subjects below")
	require.NotContains(t, out, "0 files")
	require.True(t, strings.HasPrefix(out, "Inbox: 2 letters, 2 unread"), out)
	second := lineContaining(t, out, "second")
	require.Contains(t, second, "● 2  ", "each row starts with its letter number")
	require.Contains(t, second, "me/cli → you")
	require.Equal(t, strings.Index(second, "second"), strings.Index(lineContaining(t, out, "first"), "first"))

	out, err = run(t, jackCfg, "read", "1")
	require.NoError(t, err)
	require.Contains(t, out, "first", "the number shown is the number read takes")
}

func TestHumanInboxAllShowsEndpoint(t *testing.T) {
	e := newEnv(t)
	cfgPath := filepath.Join(e.dir, "me-laptop.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{Accounts: []config.Account{{Name: "default", ServerURL: e.url, Token: e.tokens["me"]}}, InboxDir: t.TempDir(), Machine: "laptop"}))
	c := client.New(e.url, e.tokens["me"], nil).WithEndpoint("hermes.home")
	_, err := c.Me(context.Background())
	require.NoError(t, err)
	_, err = run(t, cfgPath, "send", "--to", "me+hermes.home", "--subject", "for hermes", "--body", "b")
	require.NoError(t, err)

	out, err := runTerminal(t, cfgPath, "inbox", "--all")

	require.NoError(t, err)
	require.Contains(t, lineContaining(t, out, "for hermes"), "you/cli → you/hermes")
}

// pending measures how long each request has waited: it keeps the agent format, which says so.
func TestPendingKeepsAgentFormatOnATerminal(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	_, err := run(t, meCfg, "send", "--to", "jack", "--subject", "q", "--body", "b", "--kind", "request")
	require.NoError(t, err)
	plain, err := run(t, meCfg, "pending")
	require.NoError(t, err)
	human, err := runTerminal(t, meCfg, "pending")
	require.NoError(t, err)
	require.Equal(t, plain, human)
}

// A person's `inbox --account work` does not wait for another account's server.
func TestHumanInboxAccountDoesNotAskOtherServers(t *testing.T) {
	e := newEnv(t)
	hung := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer hung.Close()
	cfgPath := filepath.Join(e.dir, "two.toml")
	require.NoError(t, config.Save(cfgPath, config.Client{Accounts: []config.Account{
		{Name: "work", ServerURL: e.url, Token: e.tokens["me"], Team: "acme"},
		{Name: "home", ServerURL: hung.URL, Token: "x", Team: "home"},
	}, DefaultAccount: "work", InboxDir: t.TempDir(), Machine: "laptop"}))

	started := time.Now()
	_, err := runTerminal(t, cfgPath, "inbox", "--account", "work")

	require.NoError(t, err)
	require.Less(t, time.Since(started), 5*time.Second)
}

// A list cut by --limit says so, as the agent format does.
func TestHumanInboxSaysWhenLimitCuts(t *testing.T) {
	jackCfg := threeLetters(t)

	out, err := runTerminal(t, jackCfg, "inbox", "--limit", "2")

	require.NoError(t, err)
	require.True(t, strings.HasPrefix(out, "Inbox: showing 2 of 3 letters, 3 unread"), out)
}
