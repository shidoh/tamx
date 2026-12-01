package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

type ruleIn struct {
	From            string `json:"from,omitempty" jsonschema:"match sender: a person or group name, no @team needed"`
	To              string `json:"to,omitempty" jsonschema:"match recipient: me (you personally) or a group name"`
	SubjectContains string `json:"subject_contains,omitempty" jsonschema:"match text in subject"`
	Kind            string `json:"kind,omitempty" jsonschema:"match kind: request or info"`
	ThreadID        int64  `json:"thread_id,omitempty" jsonschema:"match thread id"`
	Thread          string `json:"thread,omitempty" jsonschema:"for mute or ignore: match the thread of this letter (team#id)"`
	Folder          string `json:"folder,omitempty" jsonschema:"folder to file matching letters into"`
	MarkRead        bool   `json:"mark_read,omitempty" jsonschema:"mark matching letters read"`
}

type rulesIn struct {
	Action  string  `json:"action" jsonschema:"list, add, delete, mute or ignore"`
	Rule    *ruleIn `json:"rule,omitempty" jsonschema:"the rule, for action=add; for mute and ignore only the conditions are used"`
	ID      int64   `json:"id,omitempty" jsonschema:"rule number as shown by list, for action=delete"`
	Account string  `json:"account,omitempty" jsonschema:"account whose rules to manage; empty means the default account"`
}

func (t *tools) rules(ctx context.Context, _ *mcp.CallToolRequest, in rulesIn) (*mcp.CallToolResult, any, error) {
	c, acc, err := t.set.ForName(in.Account)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	switch in.Action {
	case "list":
		list, err := c.Rules(ctx)
		if err != nil {
			return t.apiFail(acc.Name, err), nil, nil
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
			return t.apiFail(acc.Name, err), nil, nil
		}
		return text(fmt.Sprintf("Added rule %d.", added.Position)), nil, nil
	case "mute", "ignore":
		return t.silence(ctx, in)
	case "delete":
		list, err := c.Rules(ctx)
		if err != nil {
			return t.apiFail(acc.Name, err), nil, nil
		}
		for _, r := range list.Rules {
			if int64(r.Position) == in.ID {
				if err := c.DeleteRule(ctx, r.ID); err != nil {
					return t.apiFail(acc.Name, err), nil, nil
				}
				return text("Deleted."), nil, nil
			}
		}
		return fail("no rule %d", in.ID), nil, nil
	default:
		return fail("action must be list, add, delete, mute or ignore"), nil, nil
	}
}

// SilenceRule turns a condition-only rule into a mute (file into Muted, read) or an ignore (no delivery) rule.
func SilenceRule(r api.Rule, ignore bool) api.Rule {
	r.Folder, r.MarkRead, r.Ignore = "", false, false
	if ignore {
		r.Ignore = true
		return r
	}
	r.Folder, r.MarkRead = model.FolderMuted, true
	return r
}

// silence adds a mute or ignore rule; a thread given as team#id is resolved on its own account.
func (t *tools) silence(ctx context.Context, in rulesIn) (*mcp.CallToolResult, any, error) {
	if in.Rule == nil {
		return fail("action %s needs a rule with conditions", in.Action), nil, nil
	}
	t.fillTeams(ctx)
	r := in.Rule
	rule := api.Rule{From: r.From, To: r.To, SubjectContains: r.SubjectContains, Kind: r.Kind, ThreadID: r.ThreadID}
	account := in.Account
	var c *client.Client
	if r.Thread != "" {
		var err error
		tctx, cancel := apiCall(ctx)
		defer cancel()
		if c, rule.ThreadID, err = t.set.ThreadOf(tctx, r.Thread, in.Account); err != nil {
			return t.apiFail(in.Account, err), nil, nil
		}
	} else {
		var err error
		if c, _, err = t.set.ForName(account); err != nil {
			return fail("%v", err), nil, nil
		}
	}
	actx, cancel := apiCall(ctx)
	defer cancel()
	added, err := c.AddRule(actx, SilenceRule(rule, in.Action == "ignore"))
	if err != nil {
		return t.apiFail(in.Account, err), nil, nil
	}
	return text(fmt.Sprintf("Added rule %d.", added.Position)), nil, nil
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
	c, acc, err := t.set.ForName(in.Account)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	d, err := c.Directory(ctx)
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	return text(FormatDirectory(d)), nil, nil
}
