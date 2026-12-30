package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/safetext"
)

// threadFolder keys the view of one thread shown in place of the letter list.
const (
	threadFolder = "*thread"
	threadLabel  = "thread"
)

// threadView is the thread shown in place of the list, and the folder to go back to.
type threadView struct {
	id         int64
	subject    string
	from       string
	fromCursor int
	// fromID is the letter (or thread) that was under the cursor there.
	fromID int64
}

// threadOpenedMsg answers t: the letters of thread id, at being the letter t was pressed on in
// view number view.
type threadOpenedMsg struct {
	gen     int
	view    int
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
	mail, gen, view := a.mail(), a.gen, a.viewSeq
	return a, func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		hs, err := mail.Thread(ctx, t.thread)
		return threadOpenedMsg{gen: gen, view: view, id: t.thread, at: t.id, letters: hs, err: err}
	}
}

// onThreadOpened shows the thread in place of the list, as a tree, the cursor on the letter t
// was pressed on; a failure (a server before 0.5.0) is told on the status line. A thread asked for
// in a view that was left since is dropped.
func (a app) onThreadOpened(msg threadOpenedMsg) app {
	if msg.view != a.viewSeq {
		return a
	}
	if msg.err != nil {
		a.actionConn = "thread not shown: " + safetext.Line(msg.err.Error(), maxStatusRunes)
		return a
	}
	a.threadView = &threadView{id: msg.id, subject: threadSubject(msg.id, msg.letters), from: a.folder,
		fromCursor: a.cursor, fromID: a.cursorID()}
	a.returnTo = 0
	a.viewSeq++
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

// leaveThread goes back to the folder the thread was opened from, the cursor on the letter it was on.
func (a app) leaveThread() (app, tea.Cmd) {
	tv := a.threadView
	a.threadView = nil
	a.folder = tv.from
	a.list, a.cursor, a.returnTo = api.MessageList{}, tv.fromCursor, tv.fromID
	a.loaded, a.maxID, a.fresh = false, 0, nil
	a.viewSeq++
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
	for _, n := range human.ThreadTree(a.list.Messages) {
		depths[n.H.ID] = n.Depth
	}
	return depths
}

// treeOrder is letters of a thread in tree order.
func treeOrder(letters []api.Header) []api.Header {
	tree := human.ThreadTree(letters)
	out := make([]api.Header, len(tree))
	for i, n := range tree {
		out[i] = n.H
	}
	return out
}

// threadPane renders rows lines of the shown thread, each w cells wide: a title, then every
// letter in tree order with its number, who wrote to whom indented under the letter it answers,
// its files and the number of that letter; the subject only when it is not the
// thread's. The open letter is marked •, the cursor row keeps › when the letter has focus.
func (a app) threadPane(rows, w int) []string {
	letters := a.list.Messages
	out := []string{fit(a.threadTitle(), w)}
	depths := a.threadDepths()
	refs := make([]string, len(letters))
	var addrs []string
	for i, h := range letters {
		refs[i] = human.Ref("", h.ID, false)
		addrs = append(addrs, human.LetterAddresses(h)...)
	}
	refs = human.PadRefs(refs)
	sh, st, now := human.NewShortener(addrs).WithSelf(a.myName()), human.NewStyles(), a.opts.Now()
	top := scrollTop(a.cursor, rows-len(out), len(letters))
	for i := top; i < len(letters) && len(out) < rows; i++ {
		h := letters[i]
		answers := ""
		if h.InReplyTo != nil {
			answers = human.Ref("", *h.InReplyTo, false)
		}
		mark := cursorMark(i == a.cursor)
		row := human.LetterRow(h, refs[i], answers, depths[h.ID], sh, now, w-ansi.StringWidth(mark), st)
		if a.open != nil && a.open.msg.ID == h.ID {
			row = strings.Replace(row, letterMark(h), strings.TrimSpace(currentMark), 1)
		}
		if s := a.threadView.subject; h.Subject != s && h.Subject != mcpserver.ReplySubject(s) {
			row += "  " + safeLine(h.Subject)
		}
		row = fit(mark+row, w)
		if i == a.cursor && a.focus == focusList {
			row = st.Selected.Render(ansi.Strip(row)) // whole row: its own colours would end the reverse
		}
		out = append(out, row)
	}
	return padRows(out, rows, w)
}

// letterMark is the mark LetterRow starts the row of h with.
func letterMark(h api.Header) string {
	if h.Read {
		return " "
	}
	return unreadMark
}
