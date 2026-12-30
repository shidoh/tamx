package mcpserver_test

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func listTools(t *testing.T, s *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	res, err := s.ListTools(context.Background(), nil)
	require.NoError(t, err)
	out := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool
	}
	return out
}

// hints are the annotations of a tool with the protocol's defaults filled in.
type hints struct{ readOnly, destructive, idempotent, openWorld bool }

func hintsOf(t *testing.T, tool *mcp.Tool) hints {
	t.Helper()
	a := tool.Annotations
	require.NotNil(t, a, tool.Name)
	orTrue := func(v *bool) bool { return v == nil || *v }
	return hints{
		readOnly:    a.ReadOnlyHint,
		destructive: !a.ReadOnlyHint && orTrue(a.DestructiveHint),
		idempotent:  !a.ReadOnlyHint && a.IdempotentHint,
		openWorld:   orTrue(a.OpenWorldHint),
	}
}

func TestToolAnnotations(t *testing.T) {
	want := map[string]hints{
		// change nothing; letters are written by other people
		"inbox": {readOnly: true, openWorld: true},
		"watch": {readOnly: true, openWorld: true},
		// the names in the user's own teams
		"directory": {readOnly: true},
		// mark letters read, read also saves files: the second call changes nothing more
		"read":   {idempotent: true, openWorld: true},
		"thread": {idempotent: true, openWorld: true},
		// every call writes one more letter to other people
		"send":  {openWorld: true},
		"reply": {openWorld: true},
		// everyone in the thread sees these
		"reopen": {idempotent: true, openWorld: true},
		"drop":   {idempotent: true, openWorld: true},
		// and these: a second call writes who did it and when anew
		"close": {openWorld: true},
		"take":  {openWorld: true},
		// the user's own mailbox
		"move":   {idempotent: true},
		"delete": {destructive: true, idempotent: true},
		// adding twice makes two rules, and deleting rule 1 twice deletes two
		"rules": {destructive: true},
	}
	tools := listTools(t, newEnv(t).session(t, "me"))
	require.Len(t, tools, len(want))
	for name, w := range want {
		require.Equal(t, w, hintsOf(t, tools[name]), name)
	}
}

// property returns the schema of a tool's argument; more names go into nested objects.
func property(t *testing.T, tool *mcp.Tool, path ...string) map[string]any {
	t.Helper()
	node, ok := tool.InputSchema.(map[string]any)
	require.True(t, ok, tool.Name)
	for _, name := range path {
		props, ok := node["properties"].(map[string]any)
		require.True(t, ok, "%s %s", tool.Name, name)
		node, ok = props[name].(map[string]any)
		require.True(t, ok, "%s %s", tool.Name, name)
	}
	return node
}

func TestSchemasListTheFixedValues(t *testing.T) {
	tools := listTools(t, newEnv(t).session(t, "me"))
	kinds := []any{"request", "info"}

	require.Equal(t, kinds, property(t, tools["send"], "kind")["enum"])
	require.Equal(t, kinds, property(t, tools["reply"], "kind")["enum"])
	require.Equal(t, kinds, property(t, tools["rules"], "rule", "kind")["enum"])
	require.Equal(t, []any{"list", "add", "delete", "mute", "ignore"}, property(t, tools["rules"], "action")["enum"])
}

// Adding the values must not cost the checks the schemas already made.
func TestSchemasStillRefuseBadArguments(t *testing.T) {
	e := newEnv(t)
	me, jack := e.session(t, "me"), e.session(t, "jack")
	letter := func(extra map[string]any) map[string]any {
		args := map[string]any{"to": []string{"jack"}, "subject": "s", "body": "b"}
		for k, v := range extra {
			args[k] = v
		}
		return args
	}
	for name, c := range map[string]struct {
		tool string
		args map[string]any
	}{
		"kind with another value":   {"send", letter(map[string]any{"kind": "question"})},
		"kind of another type":      {"send", letter(map[string]any{"kind": 1})},
		"unknown argument":          {"send", letter(map[string]any{"cc": "sam"})},
		"missing argument":          {"send", map[string]any{"to": []string{"jack"}, "body": "b"}},
		"unknown action":            {"rules", map[string]any{"action": "purge"}},
		"missing action":            {"rules", map[string]any{}},
		"rule kind, another value":  {"rules", map[string]any{"action": "add", "rule": map[string]any{"kind": "spam", "folder": "Archive"}}},
		"unknown condition of rule": {"rules", map[string]any{"action": "add", "rule": map[string]any{"cc": "sam", "folder": "Archive"}}},
	} {
		text, isErr := call(t, me, c.tool, c.args)
		require.True(t, isErr, "%s: %s", name, text)
	}
	text, _ := call(t, jack, "inbox", nil)
	require.Equal(t, "No messages.", text, "nothing was sent")
	text, _ = call(t, me, "rules", map[string]any{"action": "list"})
	require.Equal(t, "No rules.", text)
}
