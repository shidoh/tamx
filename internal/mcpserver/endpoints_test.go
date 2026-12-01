package mcpserver_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// sessionAt connects an MCP session acting as user from the given endpoint.
func (e *env) sessionAt(t *testing.T, user, endpoint string) *mcp.ClientSession {
	t.Helper()
	g, err := fileguard.New(e.repo, nil)
	require.NoError(t, err)
	set, err := accounts.New(config.Client{Accounts: []config.Account{{Name: "default", ServerURL: e.url, Token: e.tokens[user]}}}, nil, endpoint)
	require.NoError(t, err)
	require.Empty(t, set.Announce(context.Background())) // what `tamx mcp` does at start
	return connect(t, mcpserver.New(set, g, filepath.Join(t.TempDir(), "inbox"), "mcp"))
}

func TestInboxAllAndEndpointDirectory(t *testing.T) {
	e := newEnv(t)
	m1, m2 := e.sessionAt(t, "me", "mcp.m1"), e.sessionAt(t, "me", "mcp.m2")

	text, isErr := call(t, m1, "send", map[string]any{"to": []string{"me+mcp.m2"}, "subject": "note to self", "body": "b"})
	require.False(t, isErr, text)

	text, _ = call(t, m2, "inbox", nil)
	require.Contains(t, text, "note to self")
	text, _ = call(t, m1, "inbox", nil)
	require.Equal(t, "No messages.", text)
	text, _ = call(t, m1, "inbox", map[string]any{"all": true})
	require.Contains(t, text, "note to self")

	text, _ = call(t, m1, "directory", nil)
	require.Contains(t, text, "Users: ivan, me (mcp.m1, mcp.m2)")
}

func TestFormatDirectoryEndpoints(t *testing.T) {
	got := mcpserver.FormatDirectory(api.Directory{
		Users:     []string{"ivan", "sam"},
		Groups:    map[string][]string{"backend": {"ivan"}},
		Endpoints: map[string][]string{"sam": {"cli.laptop", "hermes.home"}},
	})
	require.Equal(t, "Users: ivan, sam (cli.laptop, hermes.home)\nGroups: backend (ivan)", got)
}
