package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const threadDesc = "Show a whole conversation: every letter of the thread of the given letter, received and sent, " +
	"oldest first, with who wrote to whom and which letter each answers. Use it before answering a letter " +
	"that is part of a longer exchange."

type threadIn struct {
	ID string `json:"id" jsonschema:"number of any letter of the thread, team#id"`
}

func (t *tools) thread(ctx context.Context, _ *mcp.CallToolRequest, in threadIn) (*mcp.CallToolResult, any, error) {
	t.fillTeams(ctx)
	c, acc, id, err := t.set.ForRef(in.ID, "")
	if err != nil {
		return fail("%v", err), nil, nil
	}
	ctx, cancel := apiCall(ctx)
	defer cancel()
	m, err := c.Get(ctx, id)
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	hs, err := c.Thread(ctx, m.ThreadID)
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	return text(FormatThread(acc.Team, m.ThreadID, hs)), nil, nil
}
