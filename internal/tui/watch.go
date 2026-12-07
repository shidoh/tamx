package tui

import (
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

const (
	// watchWait is how long one watch waits on the server for a letter.
	watchWait = 25 * time.Second
	// watchedRefresh is how often a tick still reloads the view while the watch works: the watch
	// reports new letters at once, the tick catches what it does not (reads, moves, deletes made
	// elsewhere).
	watchedRefresh = time.Minute
)

// watchMsg carries the answer to a watch of the open account.
type watchMsg struct {
	gen int
	res api.WatchResult
	err error
}

// watchStartMsg asks for the next watch request. Watches chain through it, so the program
// loop (and a test) sees each wait begin as a message of its own.
type watchStartMsg struct{ gen int }

// nextWatch asks for the next watch request now.
func (a app) nextWatch() tea.Cmd {
	gen := a.gen
	return func() tea.Msg { return watchStartMsg{gen: gen} }
}

// watchMail waits for letters delivered to the open account in any folder, after a.watchAfter
// once the watch has started, from now before.
func (a app) watchMail() tea.Cmd {
	mail, gen := a.mail(), a.gen
	opts := client.WatchOptions{Folder: model.FolderAll, After: a.watchAfter, FromNow: !a.watchStarted, Timeout: watchWait}
	ctx := a.opts.Context
	return func() tea.Msg {
		res, err := mail.Watch(ctx, opts)
		return watchMsg{gen: gen, res: res, err: err}
	}
}

// onWatch reloads the view when letters came, and waits again. A server older than watch is
// left to the ticks at the --poll pace; another failure waits one poll interval and retries.
func (a app) onWatch(msg watchMsg) (app, tea.Cmd) {
	if msg.err != nil {
		a.watchLive = false
		var old *client.OldServerError
		if errors.As(msg.err, &old) || a.opts.Context.Err() != nil {
			return a, nil
		}
		gen := a.gen
		return a, tea.Tick(a.opts.Poll, func(time.Time) tea.Msg { return watchStartMsg{gen: gen} })
	}
	a.watchAfter, a.watchStarted, a.watchLive = msg.res.Next, true, true
	if len(msg.res.Messages) == 0 {
		return a, a.nextWatch()
	}
	a, refresh := a.refresh()
	return a, tea.Batch(refresh, a.nextWatch())
}
