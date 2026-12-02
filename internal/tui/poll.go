package tui

import (
	"errors"
	"net/http"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/safetext"
)

// otherCountsEvery is how often a tick refreshes the counters of folders other than Inbox.
const otherCountsEvery = time.Minute

// tickMsg asks for the next poll.
type tickMsg struct{}

// listLoadedMsg carries a load of the letters of folder.
type listLoadedMsg struct {
	folder string
	list   api.MessageList
	err    error
}

// countsMsg carries unread counters by folder; with err, the ones counted before it.
type countsMsg struct {
	counts map[string]int
	err    error
}

// rulesMsg carries the rules, which name folders letters may be filed into.
type rulesMsg struct {
	rules api.RuleList
	err   error
}

// nextTick schedules the next poll.
func (a app) nextTick() tea.Cmd {
	return tea.Tick(a.opts.Poll, func(time.Time) tea.Msg { return tickMsg{} })
}

// onTick reloads the open folder and counts Inbox (every folder once otherCountsEvery has
// passed), skipping a request of the same kind still under way, and schedules the next tick.
func (a app) onTick() (app, tea.Cmd) {
	cmds := []tea.Cmd{a.nextTick()}
	if !a.loading {
		a.loading = true
		cmds = append(cmds, a.loadView())
	}
	if !a.counting {
		folders := []string{inboxFolder}
		if now := a.opts.Now(); now.Sub(a.countedAt) >= otherCountsEvery {
			folders, a.countedAt = countedFolders(a.folders()), now
		}
		a.counting = true
		cmds = append(cmds, a.countUnread(folders))
	}
	return a, tea.Batch(cmds...)
}

// loadView loads the letters of the open folder.
func (a app) loadView() tea.Cmd {
	mail, folder := a.mail(), a.folder
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		list, err := mail.List(ctx, client.ListOptions{Folder: folder, Limit: listLimit})
		return listLoadedMsg{folder: folder, list: list, err: err}
	}
}

// countUnread counts the unread letters of folders, one request each.
func (a app) countUnread(folders []string) tea.Cmd {
	mail := a.mail()
	return func() tea.Msg {
		counts := map[string]int{}
		for _, f := range folders {
			ctx, cancel := a.call()
			list, err := mail.List(ctx, client.ListOptions{Folder: f, Unread: true, Limit: 1})
			cancel()
			if err != nil {
				return countsMsg{counts: counts, err: err}
			}
			counts[f] = list.Unread
		}
		return countsMsg{counts: counts}
	}
}

// loadRules loads the rules.
func (a app) loadRules() tea.Cmd {
	mail := a.mail()
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		rules, err := mail.Rules(ctx)
		return rulesMsg{rules: rules, err: err}
	}
}

// onListLoaded shows a load of the open folder; letters above the highest id seen before it
// are new. A failed load keeps the letters on screen and says why in the status line.
func (a app) onListLoaded(msg listLoadedMsg) app {
	a.loading = false
	if msg.folder != a.folder {
		return a
	}
	if msg.err != nil {
		a.conn = connStatus(msg.err)
		return a
	}
	a.conn = ""
	fresh, maxID := map[int64]bool{}, a.maxID
	for _, h := range msg.list.Messages {
		if a.fresh[h.ID] || (a.loaded && h.ID > a.maxID) {
			fresh[h.ID] = true
		}
		maxID = max(maxID, h.ID)
	}
	a.fresh, a.maxID, a.loaded = fresh, maxID, true
	a.list = msg.list
	a.cursor = min(a.cursor, max(len(msg.list.Messages)-1, 0))
	a.seen = withSeenFolders(a.seen, msg.list.Messages)
	return a
}

// onCounts merges fresh counters into the ones shown.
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
	if msg.err != nil {
		a.conn = connStatus(msg.err)
	}
	return a
}

// onRules learns the folders the rules file into and counts every folder.
func (a app) onRules(msg rulesMsg) (app, tea.Cmd) {
	if msg.err != nil {
		a.conn = connStatus(msg.err)
	} else {
		a.rules = msg.rules
	}
	a.counting, a.countedAt = true, a.opts.Now()
	return a, a.countUnread(countedFolders(a.folders()))
}

// connStatus says what a failed poll means for the person: log in again, the server's own
// refusal, or a connection that is retried on the next tick.
func connStatus(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusUnauthorized {
			return "unauthorized: run tamx login"
		}
		return safetext.Line(apiErr.Error(), maxStatusRunes)
	}
	return safetext.Line("offline, retrying: "+err.Error(), maxStatusRunes)
}
