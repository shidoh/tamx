package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
)

// threadsView keys the TUI's own view of conversations, shown as threadsLabel and listed first.
// No real folder has this name ('*' is not allowed in folder names).
const (
	threadsView  = "*threads"
	threadsLabel = "Threads"
	// threadWindow is how many of the newest letters, of every folder and Sent, the Threads
	// view groups: the server's page size. An older letter of a thread is counted once the
	// thread is opened.
	threadWindow = 200
	// threadRowLines is how many lines one thread takes in the Threads view.
	threadRowLines = 2
)

// threadsList groups a Feed load into threads, the most recently active first, and returns the
// list the view keeps: the newest letter of each thread, in the same order, so the cursor, the
// new-letter marks and the folders seen work as in a folder.
func threadsList(feed api.MessageList) (api.MessageList, []human.Thread) {
	ts := human.GroupThreads(feed.Messages)
	last := make([]api.Header, len(ts))
	for i, t := range ts {
		last[i] = t.Last
	}
	return api.MessageList{Messages: last, Total: len(last)}, ts
}

// threadsPane renders rows lines of the Threads view, each w cells wide: two lines per thread,
// the one under the cursor highlighted.
func (a app) threadsPane(rows, w int) []string {
	ts := a.threads
	sh := human.NewShortener(human.ThreadAddresses(ts)).WithSelf(a.myName())
	st := human.NewStyles()
	now := a.opts.Now()
	top := scrollTop(a.cursor, max(rows/threadRowLines, 1), len(ts))
	refs := make([]string, len(ts))
	for i, t := range ts {
		refs[i] = human.Ref("", t.Anchor, false)
	}
	refs = human.PadRefs(refs)
	var out []string
	for i := top; i < len(ts) && len(out)+threadRowLines <= max(rows, threadRowLines); i++ {
		on := i == a.cursor
		mark := cursorMark(on)
		inner := w - len([]rune(mark))
		lines := human.ThreadRow(ts[i], refs[i], sh, now, inner, st)
		first := fit(mark+lines[0], w)
		if on && a.focus == focusList {
			// the row's own colours would end the reverse video at their first reset
			first = st.Selected.Render(ansi.Strip(first))
		}
		out = append(out, first, fit(cursorMark(false)+lines[1], w))
	}
	return padRows(out, rows, w)[:max(rows, 0)]
}

// threadIndex is where thread id sits in ts, so the cursor stays on its thread when new letters
// re-sort the view; at, when the thread is gone or id is 0.
func threadIndex(ts []human.Thread, id int64, at int) int {
	for i, t := range ts {
		if id != 0 && t.ID == id {
			return i
		}
	}
	return at
}

// myName is the signed-in user's name once /me answered, else empty.
func (a app) myName() string {
	if a.me == nil {
		return ""
	}
	return a.me.Name
}

// openThreadAt shows thread i of the Threads view in place of the list; esc comes back.
func (a app) openThreadAt(i int) (app, tea.Cmd) {
	if i < 0 || i >= len(a.threads) {
		return a, nil
	}
	t := a.threads[i]
	a.viewSeq++
	mail, gen, view := a.mail(), a.gen, a.viewSeq
	return a, func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		hs, err := mail.Thread(ctx, t.ID)
		return threadOpenedMsg{gen: gen, view: view, id: t.ID, at: t.Last.ID, letters: hs, err: err}
	}
}
