package tui

import (
	"errors"
	"net/http"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
)

// otherCountsEvery is how often a tick refreshes the counters of folders other than Inbox.
const otherCountsEvery = time.Minute

// tickMsg asks for the next poll.
type tickMsg struct{}

// listLoadedMsg carries load number seq, of the letters of folder.
type listLoadedMsg struct {
	gen    int
	seq    int
	folder string
	list   api.MessageList
	err    error
}

// countsMsg carries unread counters by folder; err is the first failed count, if any, and
// the folders that failed are left out of counts.
type countsMsg struct {
	gen    int
	counts map[string]int
	err    error
}

// rulesMsg carries the rules, which name folders letters may be filed into.
type rulesMsg struct {
	gen   int
	rules api.RuleList
	err   error
}

// nextTick schedules the next poll.
func (a app) nextTick() tea.Cmd {
	return tea.Tick(a.opts.Poll, func(time.Time) tea.Msg { return tickMsg{} })
}

// onTick schedules the next tick and refreshes the view; while the watch works it refreshes
// only once watchedRefresh has passed (the watch reloads the view when letters come).
func (a app) onTick() (app, tea.Cmd) {
	if a.watchLive && a.opts.Now().Sub(a.refreshedAt) < watchedRefresh {
		return a, a.nextTick()
	}
	a, refresh := a.refresh()
	return a, tea.Batch(a.nextTick(), refresh)
}

// refresh reloads the open folder and counts Inbox (every folder once otherCountsEvery has
// passed, after the rules if their last load failed), asks /me again until it answers,
// skipping a request of the same kind still under way.
func (a app) refresh() (app, tea.Cmd) {
	a.refreshedAt = a.opts.Now()
	var cmds []tea.Cmd
	if a.me == nil && !a.meLoading {
		a.meLoading = true
		cmds = append(cmds, a.loadMe())
	}
	if !a.loading {
		a = a.startLoad()
		cmds = append(cmds, a.loadView())
	}
	if !a.counting {
		a.counting = true
		now := a.opts.Now()
		switch {
		case now.Sub(a.countedAt) < otherCountsEvery:
			cmds = append(cmds, a.countUnread([]string{inboxFolder}))
		case a.rulesFailed:
			// onRules counts every folder once the rules answer.
			cmds = append(cmds, a.loadRules())
		default:
			a.countedAt = now
			cmds = append(cmds, a.countUnread(countedFolders(a.folders())))
		}
	}
	return a, tea.Batch(cmds...)
}

// startLoad numbers a new load of the list; an answer to an earlier one is dropped.
func (a app) startLoad() app {
	a.loading = true
	a.loadSeq++
	return a
}

// loadView loads the letters of the open folder as load number a.loadSeq.
func (a app) loadView() tea.Cmd {
	mail, folder, seq, gen, folders := a.mail(), a.folder, a.loadSeq, a.gen, countedFolders(a.folders())
	var thread int64
	var query string
	if a.search != nil {
		query = a.search.query
	}
	if a.threadView != nil {
		thread = a.threadView.id
	}
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		if folder == threadFolder {
			list, err := mail.Thread(ctx, thread)
			return listLoadedMsg{gen: gen, seq: seq, folder: folder, list: api.MessageList{Messages: treeOrder(list), Total: len(list)}, err: err}
		}
		if folder == searchFolder {
			list, err := mail.List(ctx, client.ListOptions{Folder: model.FolderAll, All: true, Limit: listLimit, Search: query})
			return listLoadedMsg{gen: gen, seq: seq, folder: folder, list: list, err: err}
		}
		if folder == threadsView {
			list, err := loadFeed(ctx, mail, folders, threadWindow)
			return listLoadedMsg{gen: gen, seq: seq, folder: folder, list: list, err: err}
		}
		if folder == feedView {
			list, err := loadFeed(ctx, mail, folders, listLimit)
			return listLoadedMsg{gen: gen, seq: seq, folder: folder, list: list, err: err}
		}
		list, err := mail.List(ctx, client.ListOptions{Folder: folder, Limit: listLimit})
		return listLoadedMsg{gen: gen, seq: seq, folder: folder, list: list, err: err}
	}
}

// countUnread counts the unread letters of folders, one request each.
func (a app) countUnread(folders []string) tea.Cmd {
	mail, gen := a.mail(), a.gen
	return func() tea.Msg {
		msg := countsMsg{gen: gen, counts: map[string]int{}}
		for _, f := range folders {
			ctx, cancel := a.call()
			list, err := mail.List(ctx, client.ListOptions{Folder: f, Unread: true, Limit: 1})
			cancel()
			if err != nil {
				if msg.err == nil {
					msg.err = err
				}
				continue
			}
			msg.counts[f] = list.Unread
		}
		return msg
	}
}

// loadRules loads the rules.
func (a app) loadRules() tea.Cmd {
	mail, gen := a.mail(), a.gen
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		rules, err := mail.Rules(ctx)
		return rulesMsg{gen: gen, rules: rules, err: err}
	}
}

// onListLoaded shows the latest load of the open folder; letters above the highest id seen
// before it are new. A failed load keeps the letters on screen and says why in the status
// line. The answer to an earlier load is dropped and the latest one is still awaited.
func (a app) onListLoaded(msg listLoadedMsg) app {
	if msg.seq != a.loadSeq {
		return a
	}
	a.loading = false
	if msg.err != nil {
		a.listConn = connStatus(msg.err)
		return a
	}
	a.listConn = ""
	was := a.cursorID()
	a.returnTo = 0
	if msg.folder == threadsView {
		msg.list, a.threads = threadsList(msg.list)
	}
	fresh, maxID := map[int64]bool{}, a.maxID
	for _, h := range msg.list.Messages {
		if a.fresh[h.ID] || (a.loaded && h.ID > a.maxID) {
			fresh[h.ID] = true
		}
		maxID = max(maxID, h.ID)
	}
	a.fresh, a.maxID, a.loaded = fresh, maxID, true
	a.list = msg.list
	a.cursor = a.cursorOn(was)
	a.seen = withSeenFolders(a.seen, msg.list.Messages)
	return a
}

// cursorID is the letter under the list cursor (the thread, in the Threads view), or the one the
// cursor returns to while the list is still loading; 0 when there is none.
func (a app) cursorID() int64 {
	switch {
	case a.returnTo != 0:
		return a.returnTo
	case a.folder == threadsView && a.cursor < len(a.threads):
		return a.threads[a.cursor].ID
	case a.folder != threadsView && a.cursor < len(a.list.Messages):
		return a.list.Messages[a.cursor].ID
	}
	return 0
}

// cursorOn is the row of letter (or thread) id in the list just loaded, so the cursor stays on it
// when new mail moves the rows; the old row, or the last one, when it is gone.
func (a app) cursorOn(id int64) int {
	if a.folder == threadsView {
		return clamp(threadIndex(a.threads, id, a.cursor), len(a.threads))
	}
	if i := a.listIndex(id); i >= 0 {
		return i
	}
	return clamp(a.cursor, len(a.list.Messages))
}

// onCounts merges fresh counters into the ones shown; the status says whether a count failed.
func (a app) onCounts(msg countsMsg) app {
	a.counting = false
	counts := make(map[string]int, len(a.counts)+len(msg.counts))
	for f, n := range a.counts {
		counts[f] = n
	}
	for f, n := range msg.counts {
		counts[f] = n
	}
	a.counts = counts
	a.countConn = ""
	if msg.err != nil {
		a.countConn = connStatus(msg.err)
	}
	return a
}

// onRules learns the folders the rules file into and counts every folder.
func (a app) onRules(msg rulesMsg) (app, tea.Cmd) {
	a.rulesFailed = msg.err != nil
	if msg.err != nil {
		a.countConn = connStatus(msg.err)
	} else {
		a.rules = msg.rules
	}
	a.counting, a.countedAt = true, a.opts.Now()
	return a, a.countUnread(countedFolders(a.folders()))
}

// connStatus says what a failed poll means for the person: log in again, the server's own
// refusal, a server too old for the request, or a connection that is retried on the next tick.
func connStatus(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusUnauthorized {
			return "unauthorized: run tamx login"
		}
		return safetext.Line(apiErr.Error(), maxStatusRunes)
	}
	var old *client.OldServerError
	if errors.As(err, &old) {
		return safetext.Line(old.Error(), maxStatusRunes)
	}
	return safetext.Line("offline, retrying: "+err.Error(), maxStatusRunes)
}
