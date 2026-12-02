package mcpserver_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestDeleteToolOwnCopiesOnly(t *testing.T) {
	e := newEnv(t)
	me, ivan := e.session(t, "me"), e.session(t, "ivan")

	tools, err := ivan.ListTools(context.Background(), &mcp.ListToolsParams{})
	require.NoError(t, err)
	var found bool
	for _, tool := range tools.Tools {
		if tool.Name == "delete" {
			found = true
			require.Contains(t, tool.Description, "confirmation")
			require.NotContains(t, string(mustJSON(t, tool.InputSchema)), "everyone", "agents cannot delete for everyone")
		}
	}
	require.True(t, found)

	_, isErr := call(t, me, "send", map[string]any{"to": []string{"ivan"}, "subject": "s", "body": "b"})
	require.False(t, isErr)
	text, isErr := call(t, ivan, "delete", map[string]any{"ids": []string{"1-3"}})
	require.False(t, isErr, text)
	require.Equal(t, "Deleted 1 letter(s): acme#1.", text)
	text, _ = call(t, ivan, "inbox", map[string]any{})
	require.Equal(t, "No messages.", text)
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
