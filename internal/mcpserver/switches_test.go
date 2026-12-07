package mcpserver_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/mcpserver"
)

// sessionWith connects user to a tamx MCP server built with opts and returns its inbox dir too.
func (e *env) sessionWith(t *testing.T, user string, opts ...mcpserver.Option) (*mcp.ClientSession, string) {
	t.Helper()
	g, err := fileguard.New(e.repo, nil)
	require.NoError(t, err)
	inbox := filepath.Join(t.TempDir(), "inbox")
	set := newSet(t, config.Account{Name: "default", ServerURL: e.url, Token: e.tokens[user]})
	return connect(t, mcpserver.New(set, g, inbox, "mcp", opts...)), inbox
}

func toolDescriptions(t *testing.T, s *mcp.ClientSession) map[string]string {
	t.Helper()
	res, err := s.ListTools(context.Background(), nil)
	require.NoError(t, err)
	out := map[string]string{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool.Description
	}
	return out
}

func TestWithoutRulesHidesTheRulesTool(t *testing.T) {
	e := newEnv(t)
	me, _ := e.sessionWith(t, "me", mcpserver.WithoutRules())

	tools := toolDescriptions(t, me)

	require.NotContains(t, tools, "rules")
	require.Len(t, tools, 13)
	for name, d := range tools {
		require.NotContains(t, d, "rules tool", name)
	}
}

func TestWithoutAttachmentsReadListsFilesButSavesNothing(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, os.WriteFile(filepath.Join(e.repo, "notes.md"), []byte("hello world"), 0o600))
	me := e.session(t, "me")
	text, isErr := call(t, me, "send", map[string]any{
		"to": []string{"jack"}, "subject": "doc", "body": "see file", "files": []string{"notes.md"},
	})
	require.False(t, isErr, text)
	id := sendID(t, text)
	jack, inbox := e.sessionWith(t, "jack", mcpserver.WithoutAttachments())

	text, isErr = call(t, jack, "read", map[string]any{"id": id})

	require.False(t, isErr, text)
	require.Contains(t, text, "see file")
	require.Contains(t, text, "notes.md (11 bytes)")
	require.Contains(t, text, "attachments not saved: mcp_attachments is off in the tamx config; the user can save them with `tamx read "+id+"`")
	_, err := os.Stat(inbox)
	require.True(t, os.IsNotExist(err), "nothing saved locally")
	text, _ = call(t, jack, "inbox", map[string]any{"unread": true})
	require.Equal(t, "No messages.", text, "read still marks the letter read")
}

func TestWithoutAttachmentsRefusesSendingFiles(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, os.WriteFile(filepath.Join(e.repo, "notes.md"), []byte("x"), 0o600))
	me, _ := e.sessionWith(t, "me", mcpserver.WithoutAttachments())
	jack := e.session(t, "jack")
	const refusal = "attachments are turned off for agents (mcp_attachments = false)"

	text, isErr := call(t, me, "send", map[string]any{
		"to": []string{"jack"}, "subject": "x", "body": "y", "files": []string{"notes.md"},
	})
	require.True(t, isErr)
	require.Contains(t, text, refusal)

	text, isErr = call(t, me, "send", map[string]any{"to": []string{"jack"}, "subject": "x", "body": "plain"})
	require.False(t, isErr, text)
	id := sendID(t, text)
	text, isErr = call(t, me, "reply", map[string]any{"id": id, "body": "z", "files": []string{"notes.md"}})
	require.True(t, isErr)
	require.Contains(t, text, refusal)

	require.Zero(t, e.posts.Load(), "nothing uploaded")
	text, _ = call(t, jack, "inbox", map[string]any{})
	require.Contains(t, text, id+" ")
	require.NotContains(t, text, "Re: x")
}

func TestWithoutAttachmentsDescriptionsDoNotOfferFiles(t *testing.T) {
	e := newEnv(t)
	me, _ := e.sessionWith(t, "me", mcpserver.WithoutAttachments())

	tools := toolDescriptions(t, me)

	for _, name := range []string{"send", "reply", "read"} {
		require.Contains(t, tools[name], "mcp_attachments", name)
	}
	require.NotContains(t, tools["read"], "save its files")
}
