package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shidoh/tamx/internal/api"
)

type ruleIn struct {
	From            string `json:"from,omitempty" jsonschema:"match sender"`
	To              string `json:"to,omitempty" jsonschema:"match recipient; me means you"`
	SubjectContains string `json:"subject_contains,omitempty" jsonschema:"match text in subject"`
	Kind            string `json:"kind,omitempty" jsonschema:"match kind: request or info"`
	ThreadID        int64  `json:"thread_id,omitempty" jsonschema:"match thread id"`
	Folder          string `json:"folder,omitempty" jsonschema:"folder to file matching letters into"`
	MarkRead        bool   `json:"mark_read,omitempty" jsonschema:"mark matching letters read"`
}

type rulesIn struct {
	Action  string  `json:"action" jsonschema:"list, add or delete"`
	Rule    *ruleIn `json:"rule,omitempty" jsonschema:"the rule, for action=add"`
	ID      int64   `json:"id,omitempty" jsonschema:"rule number as shown by list, for action=delete"`
	Account string  `json:"account,omitempty" jsonschema:"account whose rules to manage; empty means the default account"`
}

func (t *tools) rules(ctx context.Context, _ *mcp.CallToolRequest, in rulesIn) (*mcp.CallToolResult, any, error) {
	c, _, err := t.set.ForName(in.Account)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	switch in.Action {
	case "list":
		list, err := c.Rules(ctx)
		if err != nil {
			return apiFail(err), nil, nil
		}
		return text(FormatRules(list.Rules)), nil, nil
	case "add":
		if in.Rule == nil {
			return fail("action add needs a rule"), nil, nil
		}
		r := in.Rule
		added, err := c.AddRule(ctx, api.Rule{
			From: r.From, To: r.To, SubjectContains: r.SubjectContains, Kind: r.Kind,
			ThreadID: r.ThreadID, Folder: r.Folder, MarkRead: r.MarkRead,
		})
		if err != nil {
			return apiFail(err), nil, nil
		}
		return text(fmt.Sprintf("Added rule %d.", added.Position)), nil, nil
	case "delete":
		list, err := c.Rules(ctx)
		if err != nil {
			return apiFail(err), nil, nil
		}
		for _, r := range list.Rules {
			if int64(r.Position) == in.ID {
				if err := c.DeleteRule(ctx, r.ID); err != nil {
					return apiFail(err), nil, nil
				}
				return text("Deleted."), nil, nil
			}
		}
		return fail("no rule %d", in.ID), nil, nil
	default:
		return fail("action must be list, add or delete"), nil, nil
	}
}

type directoryIn struct {
	Account string `json:"account,omitempty" jsonschema:"account to list; empty means every account, one section each"`
}

func (t *tools) directory(ctx context.Context, _ *mcp.CallToolRequest, in directoryIn) (*mcp.CallToolResult, any, error) {
	t.fillTeams(ctx)
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	if in.Account == "" && !t.set.Single() {
		dirs, failed := t.set.Directories(ctx)
		return text(FormatDirectories(dirs, failed)), nil, nil
	}
	c, _, err := t.set.ForName(in.Account)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	d, err := c.Directory(ctx)
	if err != nil {
		return apiFail(err), nil, nil
	}
	return text(FormatDirectory(d)), nil, nil
}
