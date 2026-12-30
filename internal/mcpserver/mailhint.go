package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

const (
	// hintInterval is the least time between two checks for new letters.
	hintInterval = time.Minute
	// hintTimeout ends a check that a server does not answer.
	hintTimeout = 5 * time.Second
	// hintLimit is the most letters of an account a check looks at; more are told as "100+".
	hintLimit = 100
)

// WithMailHint adds a line to a tool result when unread letters came in that the session has not
// seen (mcp_mail_hint): an agent otherwise learns of mail only by asking. The line holds a count
// and the user's own account names, never anything a letter or a server says.
func WithMailHint() Option {
	return func(o *options) { o.mailHint, o.hintEvery = true, hintInterval }
}

// mailHint counts letters that are news to the session. Tool calls start a check in the
// background, and a later call carries what it found, so no call waits for one. The positions
// here are its own: the cursors of watch stay where they are. A nil mailHint does nothing.
type mailHint struct {
	set   *accounts.Set
	every time.Duration

	mu       sync.Mutex
	checking bool
	checked  time.Time                              // when the last check started
	mail     map[string]mailState                   // by account name
	alive    map[*mcp.ServerSession]context.Context // done when the session ends
}

// mailState is what the session knows of the Inbox of one account.
type mailState struct {
	upTo  int64          // letters up to this one were listed or announced
	shown map[int64]bool // later ones that a call showed
	found []int64        // unread letters the last check found
	more  bool           // there are more than it looked at
}

func newMailHint(set *accounts.Set, every time.Duration) *mailHint {
	return &mailHint{set: set, every: every, mail: map[string]mailState{}, alive: map[*mcp.ServerSession]context.Context{}}
}

// middleware adds the hint to tool results and starts the checks. inbox and watch neither carry
// a hint nor start a check: they answer the question themselves.
func (h *mailHint) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		call, isCall := req.(*mcp.CallToolRequest)
		r, ok := res.(*mcp.CallToolResult)
		if err != nil || !isCall || !ok || call.Params.Name == toolInbox || call.Params.Name == toolWatch {
			return res, err
		}
		if !r.IsError && ctx.Err() == nil { // nobody reads the result of a cancelled call
			if line := h.take(); line != "" {
				r.Content = append(r.Content, &mcp.TextContent{Text: line})
			}
		}
		h.check(call.Session)
		return res, err
	}
}

// looked notes a listing of the account's Inbox as it is: the letters up to upTo are no news.
func (h *mailHint) looked(account string, upTo int64) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.mail[account] = h.mail[account].after(upTo)
}

// saw notes letters of the account that a call showed.
func (h *mailHint) saw(account string, ids ...int64) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.mail[account]
	shown := make(map[int64]bool, len(s.shown)+len(ids))
	for id := range s.shown {
		shown[id] = true
	}
	for _, id := range ids {
		if id > s.upTo {
			shown[id] = true
		}
	}
	s.shown = shown
	h.mail[account] = s
}

// after keeps the check results beyond upTo: a limited watch may only show the oldest ones.
func (s mailState) after(upTo int64) mailState {
	out := mailState{upTo: max(s.upTo, upTo), shown: map[int64]bool{}, found: s.found, more: s.more}
	for id := range s.shown {
		if id > out.upTo {
			out.shown[id] = true
		}
	}
	return out
}

// listed notes a listing of inbox with the options opts. One of the whole Inbox covers every letter
// up to the newest it shows; a narrower one covers only what it shows, since it hides others.
func (h *mailHint) listed(opts client.ListOptions, asked []accounts.Entry, hs []accounts.Header) {
	whole := !opts.Awaiting && !opts.Owed && !opts.Open && opts.Search == "" && wholeInbox(opts.Folder, opts.From)
	for _, e := range asked {
		var ids []int64
		for _, l := range hs {
			if l.Account == e.Account.Name {
				ids = append(ids, l.ID)
			}
		}
		h.saw(e.Account.Name, ids...)
		if whole {
			h.looked(e.Account.Name, slices.Max(append(ids, 0)))
		}
	}
}

// watched notes what a watch with the options opts returned for the account.
func (h *mailHint) watched(account string, opts client.WatchOptions, res api.WatchResult) {
	h.saw(account, letterIDs(res.Messages)...)
	if wholeInbox(opts.Folder, opts.From) {
		h.looked(account, res.Next)
	}
}

func letterIDs(hs []api.Header) []int64 {
	ids := make([]int64, len(hs))
	for i, l := range hs {
		ids[i] = l.ID
	}
	return ids
}

// wholeInbox tells whether a listing of folder, from the sender from, leaves out nothing of Inbox.
func wholeInbox(folder, from string) bool {
	return from == "" && (folder == model.FolderInbox || folder == model.FolderAll)
}

// news are the letters the last check found that the session has not seen since.
func (s mailState) news() []int64 {
	var out []int64
	for _, id := range s.found {
		if id > s.upTo && !s.shown[id] {
			out = append(out, id)
		}
	}
	return out
}

// take returns the line that announces the new letters found so far, "" without any, and counts
// them as announced.
func (h *mailHint) take() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	total, plus := 0, ""
	var names []string
	for _, e := range h.set.Usable() {
		name := e.Account.Name
		s := h.mail[name]
		news := s.news()
		if len(news) == 0 {
			continue
		}
		mark := ""
		if s.more && slices.Min(s.found) > s.upTo { // the older ones it did not look at may be new too
			mark, plus = "+", "+"
		}
		total += len(news)
		names = append(names, fmt.Sprintf("%s %d%s", clean(name), len(news), mark))
		h.mail[name] = s.after(slices.Max(news))
	}
	if total == 0 {
		return ""
	}
	letters, in := "letters", ""
	if total == 1 && plus == "" {
		letters = "letter"
	}
	if !h.set.Single() {
		in = " (" + strings.Join(names, ", ") + ")"
	}
	return fmt.Sprintf("[tamx] %d%s new %s since you last looked%s: inbox unread=true.", total, plus, letters, in)
}

// check asks the servers for new letters in the background, unless a check is under way or the
// last one started less than h.every ago. It ends with the session at the latest.
func (h *mailHint) check(session *mcp.ServerSession) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.checking || (!h.checked.IsZero() && time.Since(h.checked) < h.every) {
		return
	}
	h.checking, h.checked = true, time.Now()
	go h.run(h.lifetime(session))
}

// lifetime is a context that ends when the session does. h.mu is held.
func (h *mailHint) lifetime(session *mcp.ServerSession) context.Context {
	if ctx, ok := h.alive[session]; ok {
		return ctx
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.alive[session] = ctx
	go func() {
		defer cancel()
		_ = session.Wait() // however it ended, it is over
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.alive, session)
	}()
	return ctx
}

// run is one check: every account at once, each result kept as soon as it is there. An account
// that does not answer is left as it was: the next check asks it again.
func (h *mailHint) run(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, hintTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, e := range h.set.Usable() {
		wg.Go(func() {
			list, err := e.Client.List(ctx, client.ListOptions{Folder: model.FolderInbox, Unread: true, Limit: hintLimit})
			if err != nil {
				return
			}
			var found []int64
			for _, m := range list.Messages {
				if !m.Read {
					found = append(found, m.ID)
				}
			}
			h.mu.Lock()
			defer h.mu.Unlock()
			s := h.mail[e.Account.Name]
			s.found, s.more = found, list.Unread > len(list.Messages)
			h.mail[e.Account.Name] = s
		})
	}
	wg.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.checking = false
}
