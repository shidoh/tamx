package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/localstore"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	// threadPages is how many pages of older letters one press of t loads looking for a thread.
	threadPages = 5
	// transferTimeout bounds saving a letter with its attachments, as in the CLI.
	transferTimeout = 10 * time.Minute
	// tabSpaces stands in for a tab of a letter body, which has no width of its own on screen.
	tabSpaces = "    "
	// threadNotLoaded ends a thread that paging did not follow to its first letter.
	threadNotLoaded = "(older letters of this thread not loaded)"
	// currentMark points at the open letter in its thread.
	currentMark = "• "
)

// errNoInboxDir refuses to save when the account has no folder for letters; Save would
// otherwise write into the working directory.
var errNoInboxDir = errors.New("no inbox folder configured for this account")

// openLetter is the letter shown in the letter pane.
type openLetter struct {
	msg api.Message
	// groups are the groups among the recipients, from the letter's header in the list.
	groups []string
	// older are letters of the thread found by paging; pagedTo is the lowest id paged so far.
	older   []api.Header
	pagedTo int64
	// paging is true while t loads; started tells that paging reached the thread's first
	// letter; more that it gave up after threadPages pages with older letters left.
	paging, started, more bool
	// attAt is the attachment under the cursor.
	attAt int
	// saving is true while the letter is being saved; saveDir and saved are where it went.
	saving  bool
	saveDir string
	saved   []string
	saveErr string
	// scroll is the first line of the letter pane shown.
	scroll int
}

// letterMsg answers a Get of letter id and the MarkRead that followed it.
type letterMsg struct {
	gen     int
	id      int64
	msg     api.Message
	err     error
	markErr error
}

// threadMsg carries letters of the thread of letter id found by paging down to pagedTo.
type threadMsg struct {
	gen           int
	id            int64
	found         []api.Header
	pagedTo       int64
	started, more bool
	err           error
}

// savedMsg answers saving letter id.
type savedMsg struct {
	gen   int
	id    int64
	dir   string
	paths []string
	err   error
}

// openSelected asks for the letter under the list cursor and marks it read.
func (a app) openSelected() (app, tea.Cmd) {
	if len(a.list.Messages) == 0 {
		return a, nil
	}
	id, mail, gen := a.list.Messages[a.cursor].ID, a.mail(), a.gen
	a.opening = id
	return a, func() tea.Msg {
		ctx, cancel := a.call()
		m, err := mail.Get(ctx, id)
		cancel()
		if err != nil {
			return letterMsg{gen: gen, id: id, err: err}
		}
		ctx, cancel = a.call()
		defer cancel()
		return letterMsg{gen: gen, id: id, msg: m, markErr: mail.MarkRead(ctx, id)}
	}
}

// onLetter shows the letter asked for last, moves focus to it and forgets its new mark; once
// it is marked read, its row shows it read.
func (a app) onLetter(msg letterMsg) app {
	if msg.id != a.opening {
		return a
	}
	a.opening = 0
	if msg.err != nil {
		a.letterConn = connStatus(msg.err)
		return a
	}
	a.letterConn = ""
	var groups []string
	if i := a.listIndex(msg.id); i >= 0 {
		groups = a.list.Messages[i].Groups
	}
	a.open = &openLetter{msg: msg.msg, groups: groups}
	a.focus = focusLetter
	a.fresh = without(a.fresh, msg.id)
	if msg.markErr != nil {
		a.letterConn = "not marked read: " + connStatus(msg.markErr)
		return a
	}
	if i := a.listIndex(msg.id); i >= 0 {
		letters := slices.Clone(a.list.Messages)
		letters[i].Read = true
		a.list.Messages = letters
	}
	return a
}

// listIndex is the position of letter id in the list, -1 if it is not there.
func (a app) listIndex(id int64) int {
	return slices.IndexFunc(a.list.Messages, func(h api.Header) bool { return h.ID == id })
}

// without returns ids less id.
func without(ids map[int64]bool, id int64) map[int64]bool {
	out := make(map[int64]bool, len(ids))
	for k, v := range ids {
		if k != id {
			out[k] = v
		}
	}
	return out
}

// thread lists the loaded letters of the open letter's thread, the open one included, oldest first.
func (a app) thread() []api.Header {
	o := a.open
	if o.msg.ThreadID == 0 {
		return nil
	}
	byID := map[int64]api.Header{o.msg.ID: {ID: o.msg.ID, ThreadID: o.msg.ThreadID, From: o.msg.From,
		Subject: o.msg.Subject, CreatedAt: o.msg.CreatedAt}}
	for _, h := range slices.Concat(a.list.Messages, o.older) {
		if _, ok := byID[h.ID]; !ok && h.ThreadID == o.msg.ThreadID {
			byID[h.ID] = h
		}
	}
	out := make([]api.Header, 0, len(byID))
	for _, h := range byID {
		out = append(out, h)
	}
	slices.SortFunc(out, func(x, y api.Header) int { return cmpID(x.ID, y.ID) })
	return out
}

// cmpID orders letter ids, which grow with the time a letter was sent.
func cmpID(x, y int64) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// loadThread pages older letters, up to threadPages pages, for more of the open letter's
// thread; it stops at the thread's first letter, whose id is the thread id.
func (a app) loadThread() (app, tea.Cmd) {
	o := a.open
	if o == nil || o.paging || o.started || o.msg.ThreadID == 0 {
		return a, nil
	}
	next := *o
	next.paging = true
	a.open = &next
	gen, mail, folder, id, thread, pagedTo := a.gen, a.mail(), a.folder, o.msg.ID, o.msg.ThreadID, o.pagedTo
	listed := a.list.Messages
	return a, func() tea.Msg {
		ctx, cancel := a.call()
		opts := threadListOptions(ctx, mail, folder)
		cancel()
		msg := threadMsg{gen: gen, id: id, pagedTo: pageStart(id, pagedTo, listed, listCovers(opts, folder))}
		if msg.pagedTo <= thread {
			msg.started = true
			return msg
		}
		for range threadPages {
			opts.BeforeID = msg.pagedTo
			ctx, cancel := a.call()
			page, err := mail.List(ctx, opts)
			cancel()
			if err != nil {
				msg.err = err
				return msg
			}
			for _, h := range page.Messages {
				msg.pagedTo = min(msg.pagedTo, h.ID)
				if h.ThreadID == thread {
					msg.found = append(msg.found, h)
				}
			}
			if len(page.Messages) < opts.Limit || msg.pagedTo <= thread {
				msg.started = true
				return msg
			}
		}
		msg.more = true
		return msg
	}
}

// listCovers tells whether the list of the open folder holds every letter that the pages opts
// asks for above its lowest one: the pages are the list's own query.
func listCovers(opts client.ListOptions, folder string) bool {
	if opts.Folder == model.FolderAll {
		return folder == feedView
	}
	return opts.Folder == folder
}

// pageStart is the id to page below: the open letter id, lowered to where earlier paging got
// and, when the list covers what is paged, to the lowest listed letter.
func pageStart(id, pagedTo int64, listed []api.Header, covered bool) int64 {
	before := id
	if covered {
		for _, h := range listed {
			before = min(before, h.ID)
		}
	}
	if pagedTo > 0 {
		before = min(before, pagedTo)
	}
	return before
}

// threadListOptions are the pages to look for a thread in: every folder on a server with the
// Feed, else the open folder (Inbox for the Feed, whose fallback has no single folder).
func threadListOptions(ctx context.Context, mail Mailbox, folder string) client.ListOptions {
	switch {
	case mail.SupportsFeed(ctx):
		return client.ListOptions{Folder: model.FolderAll, All: true, Limit: listLimit}
	case folder == feedView:
		return client.ListOptions{Folder: inboxFolder, All: true, Limit: listLimit}
	default:
		return client.ListOptions{Folder: folder, Limit: listLimit}
	}
}

// onThread adds the letters paging found to the open letter's thread.
func (a app) onThread(msg threadMsg) app {
	if a.open == nil || a.open.msg.ID != msg.id {
		return a
	}
	o := *a.open
	o.paging = false
	o.older = slices.Concat(o.older, msg.found)
	o.pagedTo, o.started, o.more = msg.pagedTo, msg.started, msg.more
	a.letterConn = ""
	if msg.err != nil {
		a.letterConn = connStatus(msg.err)
	}
	a.open = &o
	return a
}

// saveLetter saves the open letter and all its attachments into the account's inbox folder.
func (a app) saveLetter() (app, tea.Cmd) {
	if a.open == nil || a.open.saving {
		return a, nil
	}
	o := *a.open
	o.saveErr = ""
	dir := a.account().InboxDir
	if dir == "" {
		o.saveErr = errNoInboxDir.Error()
		a.open = &o
		return a, nil
	}
	o.saving = true
	a.open = &o
	mail, m, parent, gen := a.mail(), o.msg, a.opts.Context, a.gen
	return a, func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, transferTimeout)
		defer cancel()
		saved, paths, err := localstore.Save(ctx, dir, m, mail.Download)
		return savedMsg{gen: gen, id: m.ID, dir: saved, paths: paths, err: err}
	}
}

// onSaved shows where the letter was saved, or why it was not.
func (a app) onSaved(msg savedMsg) app {
	if a.open == nil || a.open.msg.ID != msg.id {
		return a
	}
	o := *a.open
	o.saving = false
	if msg.err != nil {
		o.saveErr = msg.err.Error()
	} else {
		o.saveDir, o.saved = msg.dir, msg.paths
	}
	a.open = &o
	return a
}

// letterKey handles a key of the open letter and its attachments; ok is false for a key it
// leaves to the app.
func (a app) letterKey(k string) (m app, cmd tea.Cmd, ok bool) {
	if a.open == nil {
		return a, nil, false
	}
	o := *a.open
	arrow := k == "up" || k == "k" || k == "down" || k == "j"
	switch {
	case k == "t":
		m, cmd = a.loadThread()
		return m, cmd, true
	case k == "a" && len(o.msg.Attachments) > 0:
		a.focus = focusAttachments
		return a, nil, true
	case a.focus == focusAttachments && k == "enter":
		m, cmd = a.saveLetter()
		return m, cmd, true
	case a.focus == focusAttachments && arrow:
		o.attAt = clamp(o.attAt+step(k), len(o.msg.Attachments))
	case a.focus == focusLetter && arrow:
		o.scroll = clamp(o.scroll+step(k), a.maxScroll()+1)
	default:
		return a, nil, false
	}
	a.open = &o
	return a, nil, true
}

// maxScroll is the last scroll line of the open letter at which its end is still on screen.
func (a app) maxScroll() int {
	w, h := a.size()
	_, letterHeight := a.mainHeights(h - chromeLines)
	return max(len(a.letterLines(mainWidth(w)))-max(letterHeight-borderCells, 0), 0)
}

// step is the move of an arrow key: -1 up, 1 down.
func step(k string) int {
	if k == "up" || k == "k" {
		return -1
	}
	return 1
}

// letterPane renders rows lines of the open letter, each w cells wide, from its scroll line.
func (a app) letterPane(rows, w int) []string {
	lines := a.letterLines(w)
	top := min(a.open.scroll, max(len(lines)-rows, 0))
	out := make([]string, 0, rows)
	for _, l := range lines[top:] {
		if len(out) == rows {
			break
		}
		out = append(out, fit(l, w))
	}
	return padRows(out, rows, w)
}

// letterLines are the lines of the open letter w cells wide: header, attachments, thread, body.
func (a app) letterLines(w int) []string {
	o := a.open
	m := o.msg
	head := "From: " + safeLine(m.From) + "  To: " + safeLine(strings.Join(m.To, ", "))
	if len(o.groups) > 0 {
		head += "  Groups: " + safeLine(strings.Join(o.groups, ", "))
	}
	lines := []string{head,
		"Date: " + m.CreatedAt.Local().Format("2006-01-02 15:04"),
		"Subject: " + safeLine(m.Subject)}
	lines = append(lines, a.attachmentLines()...)
	lines = append(lines, a.threadLines(w)...)
	lines = append(lines, "")
	for _, l := range strings.Split(safetext.Body(m.Body), "\n") {
		l = strings.ReplaceAll(l, "\t", tabSpaces)
		lines = append(lines, strings.Split(ansi.Wrap(l, max(w, 1), ""), "\n")...)
	}
	return lines
}

// attachmentLines list the attachments with their sizes, the cursor shown while they have
// focus, then how saving went.
func (a app) attachmentLines() []string {
	o := a.open
	if len(o.msg.Attachments) == 0 {
		return nil
	}
	lines := []string{"Attachments (enter saves the letter with all of them):"}
	for i, at := range o.msg.Attachments {
		mark := cursorMark(a.focus == focusAttachments && i == o.attAt)
		lines = append(lines, mark+safeLine(at.Name)+"  "+byteSize(at.Size))
	}
	switch {
	case o.saving:
		lines = append(lines, "saving…")
	case o.saveErr != "":
		lines = append(lines, "not saved: "+safetext.Line(o.saveErr, maxStatusRunes))
	case o.saveDir != "":
		lines = append(lines, "saved to "+safetext.Line(o.saveDir, 0))
		for _, p := range o.saved {
			lines = append(lines, "  "+safetext.Line(p, 0))
		}
	}
	return lines
}

// threadLines list the loaded letters of the thread, the open one marked, and whether older
// ones are left.
func (a app) threadLines(w int) []string {
	thread := a.thread()
	if len(thread) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("Thread: %d %s", len(thread), plural(len(thread), "letter"))}
	now := a.opts.Now()
	for _, h := range thread {
		mark := "  "
		if h.ID == a.open.msg.ID {
			mark = currentMark
		}
		lines = append(lines, mark+fit(rowTime(h.CreatedAt, now), len("Jan 02"))+" "+
			fit(safeLine(h.From), min(senderWidth, w/5))+" "+safeLine(h.Subject))
	}
	switch {
	case a.open.paging:
		lines = append(lines, "loading older letters…")
	case a.open.more:
		lines = append(lines, threadNotLoaded)
	}
	return lines
}

// plural is word for n things.
func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// byteSize renders bytes in binary units with one decimal: 512 B, 1.5 KiB, 1.0 GiB.
func byteSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}
