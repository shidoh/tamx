package mcpserver_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// sessionAt connects an MCP session acting as user from the given endpoint.
func (e *env) sessionAt(t *testing.T, user, endpoint string) *mcp.ClientSession {
	t.Helper()
	g, err := fileguard.New(e.repo, nil)
	require.NoError(t, err)
	c := client.New(e.url, e.tokens[user], nil).WithEndpoint(endpoint)
	_, err = c.Me(context.Background()) // what `tamx mcp` does at start: announce the endpoint
	require.NoError(t, err)
	srv := mcpserver.New(c, g, filepath.Join(t.TempDir(), "inbox"), "mcp")
	t1, t2 := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := srv.Connect(ctx, t1, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, t2, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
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
