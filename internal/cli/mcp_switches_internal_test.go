package cli

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// mcpToolNames builds the MCP server the way "tamx mcp" does for cfg and lists its tools.
func mcpToolNames(t *testing.T, cfg config.Client) map[string]string {
	t.Helper()
	cfg.Accounts = []config.Account{{Name: "default", ServerURL: "http://127.0.0.1:1", Token: "t"}}
	set, err := accounts.New(cfg, nil, "")
	require.NoError(t, err)
	g, err := fileguard.New(t.TempDir(), nil)
	require.NoError(t, err)
	srv := mcpserver.New(set, g, filepath.Join(t.TempDir(), "inbox"), "mcp", mcpOptions(cfg, nil)...)
	t1, t2 := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := srv.Connect(ctx, t1, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, t2, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	out := map[string]string{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool.Description
	}
	return out
}

func TestMCPConfigSwitches(t *testing.T) {
	off := false
	on := mcpToolNames(t, config.Client{})
	require.Contains(t, on, "rules")
	require.NotContains(t, on["read"], "mcp_attachments")

	limited := mcpToolNames(t, config.Client{MCPAttachments: &off, MCPRules: &off})
	require.NotContains(t, limited, "rules")
	require.Contains(t, limited["read"], "mcp_attachments = false")
}
