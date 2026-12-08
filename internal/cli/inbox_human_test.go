package cli_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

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
	require.Contains(t, second, "●  1  ")
	require.Contains(t, second, "me/cli → you")
	require.Equal(t, strings.Index(second, "second"), strings.Index(lineContaining(t, out, "first"), "first"))

	_, err = run(t, jackCfg, "read", "1")
	require.NoError(t, err)
	out, err = run(t, jackCfg, "read", "2")
	require.NoError(t, err)
	require.Contains(t, out, "first", "the human listing numbers letters like the agent one")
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
