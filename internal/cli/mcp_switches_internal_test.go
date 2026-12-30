package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// mcpSession builds the MCP server the way "tamx mcp" does for cfg, with one account on the
// server at url, and connects to it.
func mcpSession(t *testing.T, cfg config.Client, url string) *mcp.ClientSession {
	t.Helper()
	cfg.Accounts = []config.Account{{Name: "default", ServerURL: url, Token: "t"}}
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
	return cs
}

// mcpToolNames lists the tools "tamx mcp" has for cfg.
func mcpToolNames(t *testing.T, cfg config.Client) map[string]string {
	t.Helper()
	res, err := mcpSession(t, cfg, "http://127.0.0.1:1").ListTools(context.Background(), nil)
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

// mcpHint calls a tool twice against a server with one unread letter and returns what the second
// result says after the tool's own text.
func mcpHint(t *testing.T, cfg config.Client) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/me", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"name":"me","team":"acme"}`) })
	mux.HandleFunc("/api/v1/directory", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"users":["me"],"groups":{}}`) })
	mux.HandleFunc("/api/v1/messages", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"messages":[{"id":1,"thread_id":1,"from":"jack","subject":"s","kind":"info"}],"total":1,"unread":1}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cs := mcpSession(t, cfg, srv.URL)
	for range 20 { // the first call starts the check, a later one tells its result
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "directory", Arguments: map[string]any{}})
		require.NoError(t, err)
		if len(res.Content) > 1 {
			return res.Content[1].(*mcp.TextContent).Text
		}
		time.Sleep(10 * time.Millisecond)
	}
	return ""
}

func TestMCPMailHintSwitch(t *testing.T) {
	off := false
	require.Contains(t, mcpHint(t, config.Client{}), "[tamx] 1 new letter ")
	require.Empty(t, mcpHint(t, config.Client{MCPMailHint: &off}))
}
