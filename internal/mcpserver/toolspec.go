package mcpserver

import (
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ruleActions are the values of the rules tool's action.
var ruleActions = []any{"list", "add", "delete", "mute", "ignore"}

// letterKinds are the values of a letter's kind.
var letterKinds = []any{kindRequest, kindInfo}

// boundary says whether a tool reaches beyond the user's own mailbox: it writes to other people,
// or returns what they wrote.
type boundary bool

const (
	ownMailbox  boundary = false
	otherPeople boundary = true
)

// readsOnly annotates a tool that changes nothing on the server or the disk.
func readsOnly(b boundary) *mcp.ToolAnnotations {
	open := bool(b)
	return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &open}
}

// changes annotates a tool that changes something and destroys nothing. repeatable: the same call
// again has no further effect.
func changes(b boundary, repeatable bool) *mcp.ToolAnnotations {
	open, destructive := bool(b), false
	return &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: repeatable, OpenWorldHint: &open}
}

// destroys annotates a tool that may lose the user's data for good.
func destroys(b boundary, repeatable bool) *mcp.ToolAnnotations {
	a := changes(b, repeatable)
	destructive := true
	a.DestructiveHint = &destructive
	return a
}

// withValues is the input schema the SDK infers from In, with the string argument at path limited
// to values. It panics when In has no such argument, as mcp.AddTool does for a bad schema.
func withValues[In any](values []any, path ...string) *jsonschema.Schema {
	root, err := jsonschema.For[In](nil)
	if err != nil {
		panic(fmt.Sprintf("schema of %T: %v", *new(In), err))
	}
	setValues(root, values, path...)
	return root
}

// setValues limits the string argument at path below root to values.
func setValues(root *jsonschema.Schema, values []any, path ...string) {
	node := root
	for _, name := range path {
		if node = node.Properties[name]; node == nil {
			panic(fmt.Sprintf("no argument %v in the schema", path))
		}
	}
	node.Enum = values
}

// rulesSchema is the input schema of the rules tool.
func rulesSchema() *jsonschema.Schema {
	s := withValues[rulesIn](ruleActions, "action")
	setValues(s, letterKinds, "rule", "kind")
	return s
}
