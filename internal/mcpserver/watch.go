package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

const (
	defaultWatchSeconds = 25
	maxWatchSeconds     = 50
	defaultWatchLimit   = 50
)

const watchDesc = "Wait for new letters instead of polling inbox: blocks up to timeout_seconds " +
	"and returns the letters delivered since the previous watch call with the same filters, oldest first. The first call " +
	"starts just before your first inbox call, so nothing that arrived in between is missed (a letter inbox already " +
	"showed may come again); without an inbox call it starts now. " +
	"At the start of work check inbox unread=true once, then wait with watch. Watching does not mark letters read."

type watchIn struct {
	TimeoutSeconds *int   `json:"timeout_seconds,omitempty" jsonschema:"how long to wait for a letter (default 25, max 50; 0 checks without waiting)"`
	After          string `json:"after,omitempty" jsonschema:"report the letters after this one (team#id) instead of continuing from the previous call"`
	Folder         string `json:"folder,omitempty" jsonschema:"folder to watch (default Inbox; * for every folder)"`
	From           string `json:"from,omitempty" jsonschema:"only letters from this sender"`
	Unread         bool   `json:"unread,omitempty" jsonschema:"only letters that arrive unread"`
	All            bool   `json:"all,omitempty" jsonschema:"also letters sent to your other endpoints"`
	Limit          int    `json:"limit,omitempty" jsonschema:"most letters returned at once (default 50)"`
	Account        string `json:"account,omitempty" jsonschema:"watch only this account; empty means all accounts"`
}

func (in watchIn) wait() time.Duration {
	s := defaultWatchSeconds
	if in.TimeoutSeconds != nil {
		s = min(max(*in.TimeoutSeconds, 0), maxWatchSeconds)
	}
	return time.Duration(s) * time.Second
}

func (t *tools) watch(ctx context.Context, _ *mcp.CallToolRequest, in watchIn) (*mcp.CallToolResult, any, error) {
	t.fillTeams(ctx)
	entries, after, err := t.watchEntries(in)
	if err != nil {
		return fail("%v", err), nil, nil
	}
	limit := in.Limit
	if limit <= 0 {
		limit = defaultWatchLimit
	}
	folder := in.Folder
	if folder == "" {
		folder = model.FolderInbox
	}
	wait := in.wait()
	base := client.WatchOptions{Folder: folder, From: in.From, Unread: in.Unread, All: in.All, Limit: limit, Timeout: wait}
	total := len(entries)
	var failed []accounts.Failure
	if after != nil {
		t.setCursor(cursorKey(entries[0].Account.Name, base), *after)
	} else {
		entries, failed = t.startCursors(ctx, entries, base)
	}
	outs := accounts.WatchFirst(ctx, entries, func(e accounts.Entry) client.WatchOptions {
		o := base
		o.After, _ = t.cursor(cursorKey(e.Account.Name, base))
		return o
	})
	var hs []accounts.Header
	for _, o := range outs {
		if o.Err != nil {
			if !errors.Is(o.Err, context.Canceled) {
				failed = append(failed, accounts.Failure{Account: o.Account, Err: o.Err})
			}
			continue
		}
		t.setCursor(cursorKey(o.Account, base), o.Result.Next)
		t.hint.watched(o.Account, base, o.Result)
		for _, h := range o.Result.Messages {
			hs = append(hs, accounts.Header{Account: o.Account, Team: o.Team, Header: h})
		}
	}
	if total == 1 && len(failed) == 1 {
		return t.apiFail(failed[0].Account, failed[0].Err), nil, nil
	}
	return text(FormatWatch(hs, wait, failed)), nil, nil
}

// watchEntries picks the accounts to watch: that of after, of in.Account, or every account
// that is not refused. after is the cursor in.After names, nil without one.
func (t *tools) watchEntries(in watchIn) ([]accounts.Entry, *int64, error) {
	if in.After != "" {
		c, acc, id, err := t.set.ForRef(in.After, in.Account)
		if err != nil {
			return nil, nil, err
		}
		return []accounts.Entry{{Account: acc, Client: c}}, &id, nil
	}
	out, err := t.entriesOf(in.Account)
	return out, nil, err
}

// entriesOf is the named account, or with no name every account that is not refused.
func (t *tools) entriesOf(account string) ([]accounts.Entry, error) {
	if account != "" || t.set.Single() {
		c, acc, err := t.set.ForName(account)
		if err != nil {
			return nil, err
		}
		return []accounts.Entry{{Account: acc, Client: c}}, nil
	}
	var out []accounts.Entry
	for _, e := range t.set.All() {
		if _, _, err := t.set.ForName(e.Account.Name); err == nil {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no account to watch")
	}
	return out, nil
}

// startCursors fixes where the entries that have no cursor for these filters yet start (their
// startingPoint), before any of them waits: a watch cancelled or failed later then leaves a
// cursor behind, and the next call misses nothing. An entry whose server does not answer is
// returned as a failure and not watched.
func (t *tools) startCursors(ctx context.Context, entries []accounts.Entry, base client.WatchOptions) ([]accounts.Entry, []accounts.Failure) {
	var missing []accounts.Entry
	for _, e := range entries {
		if _, ok := t.cursor(cursorKey(e.Account.Name, base)); !ok {
			missing = append(missing, e)
		}
	}
	if len(missing) == 0 {
		return entries, nil
	}
	errs := make([]error, len(missing))
	var wg sync.WaitGroup
	for i, e := range missing {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start, err := t.startingPoint(ctx, e, base)
			if err != nil {
				errs[i] = err
				return
			}
			t.setCursor(cursorKey(e.Account.Name, base), start)
		}()
	}
	wg.Wait()
	failedAccounts := map[string]bool{}
	var failed []accounts.Failure
	for i, err := range errs {
		if err != nil {
			failedAccounts[missing[i].Account.Name] = true
			failed = append(failed, accounts.Failure{Account: missing[i].Account.Name, Err: err})
		}
	}
	var ready []accounts.Entry
	for _, e := range entries {
		if !failedAccounts[e.Account.Name] {
			ready = append(ready, e)
		}
	}
	return ready, failed
}

// cursorKey names a cursor: watches of one account with other filters see other letters, so
// each combination continues on its own.
func cursorKey(account string, o client.WatchOptions) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%t\x00%t", account, o.Folder, o.From, o.Unread, o.All)
}

func (t *tools) cursor(key string) (int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	id, ok := t.cursors[key]
	return id, ok
}

func (t *tools) setCursor(key string, id int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cursors[key] = id
}

// FormatWatch renders the letters a watch returned, oldest first, then the accounts that did
// not answer; with no letters it says how long it waited.
func FormatWatch(hs []accounts.Header, wait time.Duration, failed []accounts.Failure) string {
	var lines []string
	if len(hs) == 0 {
		lines = append(lines, fmt.Sprintf("No new letters in %d s.", int(wait/time.Second)))
	} else {
		lines = append(lines, inboxWarning, fmt.Sprintf("New letters: %d (oldest first)", len(hs)))
		for _, h := range hs {
			lines = append(lines, FormatHeaderLine(h))
		}
	}
	if len(failed) > 0 {
		lines = append(lines, FormatUnavailable(failed))
	}
	return strings.Join(lines, "\n")
}
