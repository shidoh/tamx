// Package mcpserver exposes tamx mail to an AI agent as MCP tools.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/fileguard"
	"github.com/shidoh/tamx/internal/localstore"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	apiTimeout      = 60 * time.Second
	transferTimeout = 10 * time.Minute
	defaultLimit    = 20
	kindRequest     = "request"
	kindInfo        = "info"
	toolInbox       = "inbox"
	toolWatch       = "watch"
)

// Version is reported as the MCP server version; the CLI sets it to the build version.
var Version = "dev"

type tools struct {
	set       *accounts.Set
	guard     *fileguard.Guard
	inboxDir  string
	clientTag string
	// noAttachments: received files are not saved and files are not attached (mcp_attachments = false).
	noAttachments bool
	hint          *mailHint // nil when mcp_mail_hint = false

	mu        sync.Mutex
	maxAttach map[string]int64     // by account name
	cursors   map[string]int64     // by account and filters (cursorKey): where the next watch continues
	baselines map[string]*baseline // by account name: where a watch without a cursor starts
}

// New builds the MCP server over the accounts of set. clientName is recorded as the letters' Client field.
func New(set *accounts.Set, g *fileguard.Guard, inboxDir, clientName string, opts ...Option) *mcp.Server {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if clientName == "" {
		clientName = "mcp"
	}
	t := &tools{set: set, guard: g, inboxDir: inboxDir, clientTag: clientName, noAttachments: o.noAttachments, maxAttach: map[string]int64{}, cursors: map[string]int64{}, baselines: map[string]*baseline{}}
	s := mcp.NewServer(&mcp.Implementation{Name: "tamx", Version: Version}, &mcp.ServerOptions{Instructions: instructions(o)})
	addTools(s, t, o)
	if o.mailHint {
		t.hint = newMailHint(set, o.hintEvery)
		s.AddReceivingMiddleware(t.hint.middleware)
	}
	if o.notice != nil {
		s.AddReceivingMiddleware(noticeMiddleware(o.notice))
	}
	return s
}

// addTools registers the tools; the switches in o change some descriptions and leave out rules.
func addTools(s *mcp.Server, t *tools, o options) {
	sendDesc, replyDesc, readDesc := fileDescriptions(o.noAttachments)
	mcp.AddTool(s, &mcp.Tool{Name: "send", Annotations: changes(otherPeople, false), InputSchema: withValues[sendIn](letterKinds, "kind"), Description: sendDesc}, t.send)
	mcp.AddTool(s, &mcp.Tool{Name: "reply", Annotations: changes(otherPeople, false), InputSchema: withValues[replyIn](letterKinds, "kind"), Description: replyDesc}, t.reply)
	mcp.AddTool(s, &mcp.Tool{Name: toolInbox, Annotations: readsOnly(otherPeople), Description: "List letter headers from other people (folder Inbox by default), from all your accounts unless account is given. awaiting=true lists requests your user sent that nobody has answered yet, whatever the folder. owed=true lists requests other people sent your user that nobody has answered yet, in every folder but Muted, read or not: what your user still owes an answer to. In a group, one member's answer clears a request for all."}, t.inbox)
	mcp.AddTool(s, &mcp.Tool{Name: "read", Annotations: changes(otherPeople, true), Description: readDesc}, t.read)
	mcp.AddTool(s, &mcp.Tool{Name: "thread", Annotations: changes(otherPeople, true), Description: threadDesc}, t.thread)
	mcp.AddTool(s, &mcp.Tool{Name: toolWatch, Annotations: readsOnly(otherPeople), Description: watchDesc}, t.watch)
	mcp.AddTool(s, &mcp.Tool{Name: "move", Annotations: changes(ownMailbox, true), Description: "Move letters to a folder (Inbox, Archive or your own folder; Sent is virtual). A range team#4-8 moves your letters in it and skips other numbers."}, t.move)
	mcp.AddTool(s, &mcp.Tool{Name: "delete", Annotations: destroys(ownMailbox, true), Description: "Delete your own copies of letters addressed to you personally (team#id, or a range team#4-8 that skips other numbers). Show the letters to the user and get their confirmation first: deleting cannot be undone. Group letters cannot be deleted: archive them with move."}, t.delete)
	if !o.noRules {
		addRulesTool(s, t)
	}
	mcp.AddTool(s, &mcp.Tool{Name: "directory", Annotations: readsOnly(ownMailbox), Description: "List users (with their endpoints) and groups you can write to, for every account unless account is given."}, t.directory)
	mcp.AddTool(s, &mcp.Tool{Name: "close", Annotations: changes(otherPeople, false), Description: "Close the thread of a letter (team#id) for everyone in it: the matter is settled, so their agents leave it alone. Close a thread when its question is answered or its work is done; a new letter in it opens it again."}, t.closeThread)
	mcp.AddTool(s, &mcp.Tool{Name: "reopen", Annotations: changes(otherPeople, true), Description: "Open a closed thread (team#id of any of its letters) again."}, t.reopenThread)
	mcp.AddTool(s, &mcp.Tool{Name: "take", Annotations: changes(otherPeople, false), Description: "Take the thread of a letter (team#id): tell everyone in it you are working on it. Before you start work on a request sent to a group, take its thread; if take is refused, someone else is on it: do not start, tell your user. force=true takes it over from its holder: only when your user says they are not on it. Drop it when you stop; closing the thread releases it too."}, t.takeThread)
	mcp.AddTool(s, &mcp.Tool{Name: "drop", Annotations: changes(otherPeople, true), Description: "Release a thread you took (team#id of any of its letters), so someone else can take it."}, t.dropThread)
}

type takeIn struct {
	ID    string `json:"id" jsonschema:"any letter of the thread, team#id"`
	Note  string `json:"note,omitempty" jsonschema:"what you are doing, shown to everyone in the thread (up to 300 characters)"`
	Force bool   `json:"force,omitempty" jsonschema:"take it over from its holder; only when your user says so"`
}

func (t *tools) takeThread(ctx context.Context, _ *mcp.CallToolRequest, in takeIn) (*mcp.CallToolResult, any, error) {
	var claim api.Claim
	return t.threadState(ctx, in.ID, func(ctx context.Context, c *client.Client, id int64) error {
		var err error
		claim, err = c.TakeThread(ctx, id, in.Note, in.Force)
		return err
	}, func(team string, id int64) string { return FormatTaken(team, id, claim) })
}

func (t *tools) dropThread(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, any, error) {
	return t.threadState(ctx, in.ID, func(ctx context.Context, c *client.Client, id int64) error {
		return c.DropThread(ctx, id)
	}, done("Dropped thread %s."))
}

type closeIn struct {
	ID   string `json:"id" jsonschema:"any letter of the thread, team#id"`
	Note string `json:"note,omitempty" jsonschema:"why it is closed, shown to everyone in the thread (up to 300 characters)"`
}

func (t *tools) closeThread(ctx context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, any, error) {
	return t.threadState(ctx, in.ID, func(ctx context.Context, c *client.Client, id int64) error {
		return c.CloseThread(ctx, id, in.Note)
	}, done("Closed thread %s."))
}

func (t *tools) reopenThread(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, any, error) {
	return t.threadState(ctx, in.ID, func(ctx context.Context, c *client.Client, id int64) error {
		return c.ReopenThread(ctx, id)
	}, done("Reopened thread %s."))
}

// threadState applies change to the thread of letter ref and answers with report(team, id).
func (t *tools) threadState(ctx context.Context, ref string, change func(context.Context, *client.Client, int64) error,
	report func(team string, id int64) string) (*mcp.CallToolResult, any, error) {
	t.fillTeams(ctx)
	c, acc, id, err := t.set.ForRef(ref, "")
	if err != nil {
		return fail("%v", err), nil, nil
	}
	callCtx, cancel := apiCall(ctx)
	defer cancel()
	if err := change(callCtx, c, id); err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	return text(report(acc.Team, id)), nil, nil
}

// done reports a thread change as format with the letter number.
func done(format string) func(string, int64) string {
	return func(team string, id int64) string { return fmt.Sprintf(format, Ref(team, id)) }
}

func addRulesTool(s *mcp.Server, t *tools) {
	mcp.AddTool(s, &mcp.Tool{Name: "rules", Annotations: destroys(ownMailbox, false), InputSchema: rulesSchema(), Description: "List, add or delete your incoming-mail rules (file letters into folders automatically). action=mute files matching letters into Muted, already read; action=ignore drops them without a trace. Rules change what your user sees: before action=add, mute or ignore, show the rule to the user and get their confirmation. Conditions: from = a person or group name (no @team needed), to = me or a group name, subject_contains, kind, thread = team#id (mute and ignore)."}, t.rules)
}

// apiCall returns a fresh context for one short API call.
func apiCall(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, apiTimeout)
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func fail(format string, a ...any) *mcp.CallToolResult {
	r := text(fmt.Sprintf(format, a...))
	r.IsError = true
	return r
}

// resultText is the text of a result made by text or fail.
func resultText(r *mcp.CallToolResult) string {
	if tc, ok := r.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

// apiFail reports a failed API call. The text comes from the network or a server, so it is
// cleaned and capped; with several accounts it names the account whose server answered.
func (t *tools) apiFail(account string, err error) *mcp.CallToolResult {
	prefix := ""
	if account != "" && !t.set.Single() {
		prefix = "server " + clean(account) + ": "
	}
	var ae *client.APIError
	if errors.As(err, &ae) {
		return fail("%s%s: %s", prefix, clean(ae.Code), safetext.Line(ae.Message, maxErrorRunes))
	}
	return fail("%s%s", prefix, safetext.Line(err.Error(), maxErrorRunes))
}

type sendIn struct {
	To      []string `json:"to" jsonschema:"recipients: user or group names, name@team for another team you have an account in, or name+endpoint for one harness on one machine (e.g. jack+hermes.home); write to yourself the same way"`
	Subject string   `json:"subject" jsonschema:"short subject line"`
	Body    string   `json:"body" jsonschema:"letter text; keep it short, put documents in files"`
	Kind    string   `json:"kind,omitempty" jsonschema:"default info"`
	Files   []string `json:"files,omitempty" jsonschema:"file paths inside the current repository or allowed folders"`
	Account string   `json:"account,omitempty" jsonschema:"account to send through; empty means by the recipients' team, else the default account"`
}

// letterKind is the kind to send a letter with: info when none is given.
func letterKind(kind string) (string, error) {
	switch kind {
	case "":
		return kindInfo, nil
	case kindRequest, kindInfo:
		return kind, nil
	}
	return "", fmt.Errorf("kind must be %q or %q", kindRequest, kindInfo)
}

func (t *tools) send(ctx context.Context, _ *mcp.CallToolRequest, in sendIn) (*mcp.CallToolResult, any, error) {
	kind, err := letterKind(in.Kind)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	if err := accounts.CheckRecipientTeams(in.To); err != nil {
		return fail("%v", err), nil, nil
	}
	if len(in.Files) > 0 && t.noAttachments {
		return fail(attachmentsOffRefusal), nil, nil
	}
	if err := CheckLetter(in.Subject, in.Body, len(in.Files), false); err != nil {
		return fail("%v", err), nil, nil
	}
	t.fillTeams(ctx)
	c, acc, err := t.set.ForRecipients(in.To, in.Account)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	atts, refusal := t.attach(ctx, c, acc, in.Files)
	if refusal != nil {
		return refusal, nil, nil
	}
	ref, err := c.SendRetry(ctx, apiTimeout, api.SendRequest{
		To: in.To, Subject: in.Subject, Body: in.Body, Kind: kind, Client: t.clientTag, Attachments: atts,
	})
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	return text(fmt.Sprintf("Sent %s to %s (thread %d), %d file(s).", Ref(acc.Team, ref.ID), strings.Join(in.To, ", "), ref.ThreadID, len(atts))), nil, nil
}

type replyIn struct {
	ID    string   `json:"id" jsonschema:"number of the letter to answer, team#id as shown by inbox"`
	Body  string   `json:"body" jsonschema:"reply text"`
	Kind  string   `json:"kind,omitempty" jsonschema:"default info"`
	All   *bool    `json:"all,omitempty" jsonschema:"answer everyone on the letter (default true)"`
	Files []string `json:"files,omitempty" jsonschema:"file paths inside the current repository or allowed folders"`
}

func (t *tools) reply(ctx context.Context, _ *mcp.CallToolRequest, in replyIn) (*mcp.CallToolResult, any, error) {
	kind, err := letterKind(in.Kind)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	if len(in.Files) > 0 && t.noAttachments {
		return fail(attachmentsOffRefusal), nil, nil
	}
	if err := CheckLetter("", in.Body, len(in.Files), true); err != nil {
		return fail("%v", err), nil, nil
	}
	t.fillTeams(ctx)
	c, acc, id, err := t.set.ForRef(in.ID, "")
	if err != nil {
		return fail("%v", err), nil, nil
	}
	getCtx, cancelGet := apiCall(ctx)
	defer cancelGet()
	orig, err := c.Get(getCtx, id)
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	atts, refusal := t.attach(ctx, c, acc, in.Files)
	if refusal != nil {
		return refusal, nil, nil
	}
	subject := ReplySubject(orig.Subject)
	replyAll := in.All == nil || *in.All
	ref, err := c.SendRetry(ctx, apiTimeout, api.SendRequest{
		Subject: subject, Body: in.Body, Kind: kind, Client: t.clientTag,
		Attachments: atts, InReplyTo: &id, ReplyAll: replyAll,
	})
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	return text(FormatReplied(acc.Team, ref, ReplyNotes(ctx, c, orig, ref, replyAll))), nil, nil
}

// fillTeams learns the teams missing from an old config; a failure shows up in the call itself.
func (t *tools) fillTeams(ctx context.Context) {
	ctx, cancel := apiCall(ctx)
	defer cancel()
	t.set.FillTeams(ctx)
}

// attach checks every file, then uploads them all through c. A non-nil result is a refusal
// to return as is; nothing is uploaded unless every file passed the guard.
func (t *tools) attach(ctx context.Context, c *client.Client, acc config.Account, files []string) ([]api.AttachmentRef, *mcp.CallToolResult) {
	if len(files) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	abs := make([]string, len(files))
	infos := make([]os.FileInfo, len(files))
	for i, f := range files {
		p, info, err := t.guard.CheckFile(f)
		var denied *fileguard.DeniedError
		if errors.As(err, &denied) {
			return nil, fail("File %s refused: %s. Ask the user to send it with the tamx CLI.", f, denied.Reason)
		}
		if err != nil {
			return nil, fail("File %s: %v", f, err)
		}
		abs[i], infos[i] = p, info
	}
	maxSize, err := t.maxAttachment(ctx, c, acc)
	if err != nil {
		return nil, t.apiFail(acc.Name, err)
	}
	refs := make([]api.AttachmentRef, 0, len(abs))
	for i, p := range abs {
		ref, err := c.UploadFileChecked(ctx, p, maxSize, infos[i])
		if errors.Is(err, client.ErrFileTooLarge) {
			return nil, fail("%v: too large to send. Ask the user to send it with the tamx CLI.", err)
		}
		if err != nil {
			return nil, t.apiFail(acc.Name, err)
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// maxAttachment returns the attachment limit of the account's server, asked once per account.
// The lock is not held over the network call, so a slow server does not block other accounts.
func (t *tools) maxAttachment(ctx context.Context, c *client.Client, acc config.Account) (int64, error) {
	t.mu.Lock()
	v, ok := t.maxAttach[acc.Name]
	t.mu.Unlock()
	if ok {
		return v, nil
	}
	info, err := c.Version(ctx)
	if err != nil {
		return 0, err
	}
	t.mu.Lock()
	t.maxAttach[acc.Name] = info.MaxAttachment
	t.mu.Unlock()
	return info.MaxAttachment, nil
}

type inboxIn struct {
	Folder   string `json:"folder,omitempty" jsonschema:"folder to list (default Inbox; Sent shows letters you sent)"`
	Unread   bool   `json:"unread,omitempty" jsonschema:"only unread letters"`
	From     string `json:"from,omitempty" jsonschema:"only letters from this sender"`
	Awaiting bool   `json:"awaiting,omitempty" jsonschema:"list instead the requests your user sent that nobody has answered yet; not requests from others"`
	Owed     bool   `json:"owed,omitempty" jsonschema:"list instead the unanswered requests other people sent your user; not together with awaiting"`
	All      bool   `json:"all,omitempty" jsonschema:"also show letters sent to your other endpoints, hidden otherwise"`
	Limit    int    `json:"limit,omitempty" jsonschema:"maximum letters to show (default 20)"`
	Account  string `json:"account,omitempty" jsonschema:"list only this account; empty means all accounts, newest first"`
	Open     bool   `json:"open,omitempty" jsonschema:"leave out letters of closed threads"`
	Search   string `json:"search,omitempty" jsonschema:"only letters whose subject or body contains every word (3+ characters each, case ignored, any part of a word); searches every folder unless folder is given"`
}

func (t *tools) inbox(ctx context.Context, _ *mcp.CallToolRequest, in inboxIn) (*mcp.CallToolResult, any, error) {
	if in.Owed && in.Awaiting {
		return fail("use either owed or awaiting, not both: owed lists requests to your user, awaiting those your user sent"), nil, nil
	}
	t.fillTeams(ctx)
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	entries, err := t.entriesOf(in.Account)
	if err == nil { // the listing reports a wrong account
		t.markBaselines(ctx, entries)
	}
	folder := in.Folder
	switch {
	case folder != "":
	case in.Search != "":
		folder = model.FolderAll
	default:
		folder = model.FolderInbox
	}
	sum := Summary{Folder: folder}
	switch {
	case in.Awaiting:
		sum = Summary{Folder: awaitingLabel, Warning: awaitingWarning, Now: time.Now()}
	case in.Owed:
		sum = Summary{Folder: owedLabel, Warning: owedWarning, Now: time.Now()}
	}
	if in.Search != "" {
		sum.Folder = SearchLabel(in.Search, sum.Folder)
	}
	limit := in.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	opts := client.ListOptions{Folder: folder, Unread: in.Unread, Awaiting: in.Awaiting, Owed: in.Owed, From: in.From, Limit: limit, All: in.All, Search: in.Search, Open: in.Open}
	if in.Account == "" && !t.set.Single() {
		hs, totals, failed, err := t.set.List(ctx, opts)
		if err != nil {
			return fail("%v", err), nil, nil
		}
		t.hint.listed(opts, entries, hs)
		sum.Total, sum.Unread = totals.Total, totals.Unread
		return text(FormatInbox(hs, sum, failed, FormatHeaders)), nil, nil
	}
	c, acc, err := t.set.ForName(in.Account)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	list, err := c.List(ctx, opts)
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	hs := accounts.Tag(acc, list.Messages)
	t.hint.listed(opts, entries, hs)
	sum.Total, sum.Unread = list.Total, list.Unread
	return text(FormatHeaders(hs, sum)), nil, nil
}

type readIn struct {
	ID string `json:"id" jsonschema:"letter number from inbox, team#id"`
}

func (t *tools) read(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, any, error) {
	t.fillTeams(ctx)
	c, acc, id, err := t.set.ForRef(in.ID, "")
	if err != nil {
		return fail("%v", err), nil, nil
	}
	getCtx, cancelGet := apiCall(ctx)
	defer cancelGet()
	m, err := c.Get(getCtx, id)
	if err != nil {
		return t.apiFail(acc.Name, err), nil, nil
	}
	t.hint.saw(acc.Name, id)
	files, saved := t.saveLetter(ctx, c, acc, m)
	if saved {
		markCtx, cancelMark := apiCall(ctx)
		defer cancelMark()
		if err := c.MarkRead(markCtx, id); err != nil {
			files += notMarkedWarning(Ref(acc.Team, id), err)
		}
	}
	return text(formatLetter(acc.Team, m, files)), nil, nil
}

// saveLetter saves the letter and its files locally and renders the files block of the letter:
// the paths, then a warning about what was not saved. saved is false when anything is missing:
// the letter then stays unread, so it is not forgotten. With attachments off nothing is saved,
// on purpose, and the files are only listed.
func (t *tools) saveLetter(ctx context.Context, c *client.Client, acc config.Account, m api.Message) (files string, saved bool) {
	if t.noAttachments {
		return unsavedBlock(acc.Team, m), true
	}
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	res := localstore.SaveEach(ctx, accounts.InboxDir(t.inboxDir, acc), m, c.Download)
	var paths []string
	for _, f := range res.Files {
		if f.Err == nil {
			paths = append(paths, f.Path)
		}
	}
	if res.Complete() {
		return filesBlock(paths), true
	}
	return filesBlock(paths) + notSavedWarning(Ref(acc.Team, m.ID), res), false
}

type moveIn struct {
	IDs    []string `json:"ids" jsonschema:"letter numbers to move, team#id, or ranges team#from-to"`
	Folder string   `json:"folder" jsonschema:"target folder, e.g. Archive"`
}

func (t *tools) move(ctx context.Context, _ *mcp.CallToolRequest, in moveIn) (*mcp.CallToolResult, any, error) {
	t.fillTeams(ctx)
	sels, err := t.set.GroupSelectors(in.IDs, "")
	if err != nil {
		return fail("%v", err), nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	moved := 0
	for _, sel := range sels {
		res, err := sel.Client.Move(ctx, sel.IDs, sel.Ranges, in.Folder)
		if err != nil {
			return t.apiFail(sel.Account.Name, err), nil, nil
		}
		if res.Moved == nil { // a server older than ranges does not list them
			moved += len(sel.IDs)
		} else {
			moved += len(res.Moved)
		}
	}
	return text(fmt.Sprintf("Moved %d message(s) to %s.", moved, in.Folder)), nil, nil
}

type deleteIn struct {
	IDs []string `json:"ids" jsonschema:"letter numbers to delete, team#id, or ranges team#from-to"`
}

func (t *tools) delete(ctx context.Context, _ *mcp.CallToolRequest, in deleteIn) (*mcp.CallToolResult, any, error) {
	t.fillTeams(ctx)
	sels, err := t.set.GroupSelectors(in.IDs, "")
	if err != nil {
		return fail("%v", err), nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	archive := func(refs []string) string { return "the move tool, folder Archive, ids " + strings.Join(refs, " ") }
	outs := make([]DeleteOutcome, 0, len(sels))
	for _, sel := range sels {
		res, err := sel.Client.Delete(ctx, api.DeleteRequest{IDs: sel.IDs, Ranges: sel.Ranges})
		if err != nil {
			r := t.apiFail(sel.Account.Name, err)
			var ae *client.APIError
			if errors.As(err, &ae) && ae.Code == api.CodeGroupLetter {
				r = fail("%s: %s; %sthe move tool with folder Archive", clean(ae.Code), safetext.Line(ae.Message, maxErrorRunes), GroupLetterHint)
			}
			if len(outs) > 0 { // other accounts already deleted: that cannot be undone, so say it
				r = fail("%s\nBefore that, on other accounts: %s", resultText(r), FormatDeleted(outs, archive))
			}
			return r, nil, nil
		}
		outs = append(outs, DeleteOutcome{Team: sel.Account.Team, Result: res})
	}
	return text(FormatDeleted(outs, archive)), nil, nil
}
