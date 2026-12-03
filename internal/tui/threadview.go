package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/safetext"
)

// threadFolder keys the view of one thread shown in place of the letter list.
const threadFolder = "*thread"

// threadView is the thread shown in place of the list, and the folder to go back to.
type threadView struct {
	id         int64
	subject    string
	from       string
	fromCursor int
}

// threadOpenedMsg answers t: the letters of thread id, at being the letter t was pressed on.
type threadOpenedMsg struct {
	gen     int
	id, at  int64
	letters []api.Header
	err     error
}

// showThread asks for the thread of the letter in reach (the open one, or the one under the
// list cursor); the list turns into it once it comes. Inside a thread t does nothing.
func (a app) showThread() (app, tea.Cmd) {
	t, ok := a.target()
	if !ok || t.thread == 0 || a.threadView != nil {
		return a, nil
	}
	mail, gen := a.mail(), a.gen
	return a, func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		hs, err := mail.Thread(ctx, t.thread)
		return threadOpenedMsg{gen: gen, id: t.thread, at: t.id, letters: hs, err: err}
	}
}

// onThreadOpened shows the thread in place of the list, as a tree, the cursor on the letter t
// was pressed on; a failure (a server before 0.5.0) is told on the status line.
func (a app) onThreadOpened(msg threadOpenedMsg) app {
	if msg.err != nil {
		a.actionConn = "thread not shown: " + safetext.Line(msg.err.Error(), maxStatusRunes)
		return a
	}
	a.threadView = &threadView{id: msg.id, subject: threadSubject(msg.id, msg.letters), from: a.folder, fromCursor: a.cursor}
	a.folder = threadFolder
	a = a.showThreadLetters(msg.letters)
	a.cursor = max(a.listIndex(msg.at), 0)
	a.focus = focusList
	return a
}

// showThreadLetters puts the letters of the thread into the list in tree order.
func (a app) showThreadLetters(letters []api.Header) app {
	ordered := treeOrder(letters)
	for _, h := range ordered {
		a.maxID = max(a.maxID, h.ID)
	}
	a.list = api.MessageList{Messages: ordered, Total: len(ordered)}
	a.loaded, a.loading = true, false
	a.loadSeq++ // an answer for the folder still on its way is dropped
	return a
}

// leaveThread goes back to the folder the thread was opened from, the cursor where it was.
func (a app) leaveThread() (app, tea.Cmd) {
	tv := a.threadView
	a.threadView = nil
	a.folder = tv.from
	a.list, a.cursor = api.MessageList{}, tv.fromCursor
	a.loaded, a.maxID, a.fresh = false, 0, nil
	a = a.startLoad()
	return a, a.loadView()
}

// threadSubject is the subject of the thread's first letter, else of its oldest letter shown.
func threadSubject(id int64, letters []api.Header) string {
	for _, h := range letters {
		if h.ID == id {
			return h.Subject
		}
	}
	if len(letters) > 0 {
		return letters[0].Subject
	}
	return ""
}

// threadTitle is the first line of the list while it shows a thread.
func (a app) threadTitle() string {
	n := len(a.list.Messages)
	return fmt.Sprintf("Thread: %s · %d %s · esc back to %s", safeLine(a.threadView.subject), n,
		plural(n, "letter"), folderLabel(a.threadView.from))
}

// threadDepths is how deep each letter of the shown thread sits under the letters it answers.
func (a app) threadDepths() map[int64]int {
	depths := map[int64]int{}
	for _, n := range threadTree(a.list.Messages) {
		depths[n.h.ID] = n.depth
	}
	return depths
}

// treeOrder is letters of a thread in tree order.
func treeOrder(letters []api.Header) []api.Header {
	tree := threadTree(letters)
	out := make([]api.Header, len(tree))
	for i, n := range tree {
		out[i] = n.h
	}
	return out
}

// threadRow is one letter of the shown thread: unread mark, time, then, indented under the letter
// it answers, who wrote to whom; the subject only when it is not the thread's. The open letter is
// marked.
func (a app) threadRow(h api.Header, now time.Time, depth int) string {
	mark := " "
	switch {
	case a.open != nil && a.open.msg.ID == h.ID:
		mark = strings.TrimSpace(currentMark)
	case !h.Read:
		mark = unreadMark
	}
	row := mark + " " + fit(rowTime(h.CreatedAt, now), len("Jan 02")) + " " +
		strings.Repeat(treeIndent, min(depth, maxTreeDepth)) + safeLine(h.From) + " → " + recipients(h)
	if s := a.threadView.subject; h.Subject != s && h.Subject != mcpserver.ReplySubject(s) {
		row += "  " + safeLine(h.Subject)
	}
	return row
}
