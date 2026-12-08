package human

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	// maxFieldRunes caps a server-sourced field before it is fitted to its column.
	maxFieldRunes = 200
	// unreadMark starts the row of an unread letter or of a thread with unread letters.
	unreadMark = "●"
	// countWidth is the column of "6 (2)": letters and unread ones.
	countWidth = 7
	// timeWidth fits the longest RowTime, "2006-01-02".
	timeWidth = 10
	// letterTimeWidth fits the longest LetterTime, "2006-01-02 15:04".
	letterTimeWidth = 16
	// treeIndent indents a reply under the letter it answers, up to maxTreeDepth levels.
	treeIndent   = "  "
	maxTreeDepth = 6
	// gap separates columns.
	gap = "  "
)

// Direction is who wrote to whom: "you/cli → jack/mcp" for a letter you sent once the
// shortener knows you, "you → jack/mcp" for a Sent copy otherwise.
func Direction(h api.Header, sh Shortener) string {
	from := sh.Short(line(h.From))
	if !sh.knowsSelf() && h.Folder == model.FolderSent {
		from = "you"
	}
	to := recipients(h)
	for i, r := range to {
		to[i] = sh.Short(r)
	}
	return from + " → " + strings.Join(to, ", ")
}

// outgoing reports whether h is a letter you sent: its Sent copy, or one that came back to you
// through a group, which the server lists as a delivery.
func outgoing(h api.Header, sh Shortener) bool {
	return h.Folder == model.FolderSent || sh.IsSelf(h.From)
}

// recipients are the addressees as the sender wrote them; an old server sends only the groups.
func recipients(h api.Header) []string {
	to := h.To
	if len(to) == 0 {
		to = h.Groups
	}
	out := make([]string, len(to))
	for i, r := range to {
		out[i] = line(r)
	}
	return out
}

// ThreadRow renders thread t at position pos in two lines w cells wide: what it is and who wrote
// last, then its kind and state.
func ThreadRow(t Thread, pos int, sh Shortener, now time.Time, w int, st Styles) [2]string {
	mark := " "
	if t.Unread > 0 {
		mark = unreadMark
	}
	lead := fmt.Sprintf("%s %2d%s", mark, pos, gap)
	count := fmt.Sprint(t.Letters)
	if t.Unread > 0 {
		count += fmt.Sprintf(" (%d)", t.Unread)
	}
	dir := Direction(t.Last, sh)
	// The direction is the last column: every row budgets the same third of w for it, so the
	// columns before it line up.
	dirWidth := max(w/3, 1)
	subjectWidth := max(w-ansi.StringWidth(lead)-countWidth-timeWidth-dirWidth-3*len(gap), 1)
	subject := fit(line(t.Subject), subjectWidth)
	if t.Unread > 0 {
		subject = st.Unread.Render(subject)
	}
	dirText := ansi.Truncate(dir, dirWidth, "…")
	if outgoing(t.Last, sh) {
		dirText = st.Outgoing.Render(dirText)
	}
	first := lead + subject + gap + fitRight(count, countWidth) + gap + fit(RowTime(t.Last.CreatedAt, now), timeWidth) + gap + dirText

	kind := "info"
	if t.Request {
		kind = st.Request.Render("request")
	}
	state := "open"
	switch {
	case t.Closed:
		state = "closed"
	case t.TakenBy != "":
		state = "taken by " + sh.Short(line(t.TakenBy))
	}
	second := strings.Repeat(" ", ansi.StringWidth(lead)) + kind + " · " + state
	if t.Closed {
		second = st.Closed.Render(second)
	}
	return [2]string{ansi.Truncate(first, w, "…"), ansi.Truncate(second, w, "…")}
}

// LetterRow renders letter h at position pos in one line w cells wide: unread mark, position,
// time, who wrote to whom indented depth levels, files, and the position of the letter it
// answers (0: none shown).
func LetterRow(h api.Header, pos, answers, depth int, sh Shortener, now time.Time, w int, st Styles) string {
	mark := " "
	if !h.Read {
		mark = unreadMark
	}
	dir := strings.Repeat(treeIndent, min(max(depth, 0), maxTreeDepth)) + Direction(h, sh)
	if outgoing(h, sh) {
		dir = st.Outgoing.Render(dir)
	}
	row := fmt.Sprintf("%s %2d%s", mark, pos, gap) + fit(LetterTime(h.CreatedAt, now), letterTimeWidth) + gap + dir
	if h.AttachmentCount > 0 {
		row += gap + st.Label.Render(fmt.Sprintf("%d %s", h.AttachmentCount, plural(h.AttachmentCount, "file")))
	}
	if answers > 0 {
		row += gap + st.Label.Render(fmt.Sprintf("answers %d", answers))
	}
	if !h.Read {
		row = st.Unread.Render(row)
	}
	return ansi.Truncate(row, w, "…")
}

// RowTime is the local time of a letter of today, the date of an older one, with the year when
// it is not this year's.
func RowTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("Jan 02")
	}
	return t.Format("2006-01-02")
}

// LetterTime is the date and time of a letter, with the year when it is not this year's.
func LetterTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	if t.Year() == now.Year() {
		return t.Format("Jan 02 15:04")
	}
	return t.Format("2006-01-02 15:04")
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// line makes a server-sourced field one safe line.
func line(s string) string { return safetext.Line(s, maxFieldRunes) }

// fit cuts s to w cells (an ellipsis marks the cut) and pads it with spaces to w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

// fitRight cuts s to w cells and pads it on the left to w.
func fitRight(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)) + s
}

// DirectionWidth is the width of the "who → whom" column of an inbox of hs: its longest entry,
// at most a third of w.
func DirectionWidth(hs []api.Header, sh Shortener, w int) int {
	width := 0
	for _, h := range hs {
		width = max(width, ansi.StringWidth(Direction(h, sh)))
	}
	return min(width, max(w/3, 1))
}

// InboxRow renders letter h at position pos of an inbox in one line w cells wide: unread mark,
// position, date and time, who wrote to whom in a column dirWidth wide, the subject, and its
// files when it has any.
func InboxRow(h api.Header, pos, dirWidth int, sh Shortener, now time.Time, w int, st Styles) string {
	mark := " "
	if !h.Read {
		mark = unreadMark
	}
	dir := fit(Direction(h, sh), dirWidth)
	if outgoing(h, sh) {
		dir = st.Outgoing.Render(dir)
	}
	row := fmt.Sprintf("%s %2d%s", mark, pos, gap) + fit(LetterTime(h.CreatedAt, now), letterTimeWidth) + gap + dir + gap + line(h.Subject)
	if h.AttachmentCount > 0 {
		row += gap + st.Label.Render(fmt.Sprintf("%d %s", h.AttachmentCount, plural(h.AttachmentCount, "file")))
	}
	if !h.Read {
		row = st.Unread.Render(row)
	}
	return ansi.Truncate(row, w, "…")
}
