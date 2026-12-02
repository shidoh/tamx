package mcpserver_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func callText(t *testing.T, s *mcp.ClientSession, tool string) string {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: map[string]any{}})
	require.NoError(t, err)
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestUpdateNoticeOncePerSession(t *testing.T) {
	e := newEnv(t)
	g, err := fileguard.New(e.repo, nil)
	require.NoError(t, err)
	notice := ""
	set := newSet(t, config.Account{Name: "default", ServerURL: e.url, Token: e.tokens["me"]})
	s := connect(t, mcpserver.New(set, g, filepath.Join(t.TempDir(), "inbox"), "mcp",
		mcpserver.WithNotice(func() string { return notice })))

	require.NotContains(t, callText(t, s, "directory"), "[tamx] tamx", "no notice while there is nothing newer")
	notice = "tamx 0.3.0 is available"
	require.Contains(t, callText(t, s, "directory"), "[tamx] tamx 0.3.0 is available")
	require.NotContains(t, callText(t, s, "directory"), "0.3.0 is available", "shown once")
}
