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
	// countWidth is the column of "200 (13)": letters and unread ones.
	countWidth = 8
	// timeWidth fits the longest RowTime, "Jan 2006".
	timeWidth = 8
	// minSubjectWidth is what a thread's subject keeps before the direction shrinks;
	// minDirectionWidth is the least the direction gets on the first line.
	minSubjectWidth   = 20
	minDirectionWidth = 14
	// letterTimeWidth fits the longest LetterTime, "2006-01-02 15:04".
	letterTimeWidth = 16
	// treeIndent indents a reply under the letter it answers, up to maxTreeDepth levels.
	treeIndent   = "  "
	maxTreeDepth = 6
	// minInboxSubjectWidth is the least an inbox row leaves its subject before its files and state.
	minInboxSubjectWidth = 8
	// narrowInboxWidth is the width below which an inbox row shows the short time.
	narrowInboxWidth = 80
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

// ThreadRow renders thread t, numbered ref (its anchor letter, padded by the caller), in two lines w cells wide: what it is and who wrote
// last, then its kind and state. The subject keeps at least minSubjectWidth cells: the
// direction, the last column, shrinks first, and moves to the second line when it would get
// fewer than minDirectionWidth.
func ThreadRow(t Thread, ref string, sh Shortener, now time.Time, w int, st Styles) [2]string {
	mark := " "
	if t.Unread > 0 {
		mark = unreadMark
	}
	lead := mark + " " + ref + gap
	count := fmt.Sprint(t.Letters)
	if t.Unread > 0 {
		count += fmt.Sprintf(" (%d)", t.Unread)
	}
	dir := Direction(t.Last, sh)
	if outgoing(t.Last, sh) {
		dir = st.Outgoing.Render(dir)
	}
	// rest is what the subject and the direction share; on a narrow line the time goes to the
	// second line too.
	when := fit(RowTime(t.Last.CreatedAt, now), timeWidth)
	rest := w - ansi.StringWidth(lead) - countWidth - timeWidth - 3*len(gap)
	timeOnFirst := rest >= minSubjectWidth
	if !timeOnFirst {
		rest += timeWidth + len(gap)
	}
	dirWidth := min(max(w/3, 1), rest-minSubjectWidth-len(gap))
	dirOnFirst := dirWidth >= minDirectionWidth
	subjectWidth := max(rest, 1)
	if dirOnFirst {
		subjectWidth = rest - len(gap) - dirWidth
	}
	subject := fit(line(t.Subject), subjectWidth)
	if t.Unread > 0 {
		subject = st.Unread.Render(subject)
	}
	first := lead + subject + gap + fitRight(count, countWidth)
	if timeOnFirst {
		first += gap + when
	}
	if dirOnFirst {
		first += gap + ansi.Truncate(dir, dirWidth, "…")
	}

	kind := "info"
	if t.Request {
		kind = st.Request.Render("request")
	}
	second := kind
	if state := ThreadState(t, sh); state != "" {
		second += " · " + state
	}
	if t.Closed {
		second = st.Closed.Render(second)
	}
	// On a narrow line what moved down comes first, the direction before the time: who wrote
	// matters more than the kind and state.
	var moved []string
	if !dirOnFirst {
		moved = append(moved, dir)
	}
	if !timeOnFirst {
		moved = append(moved, strings.TrimSpace(when))
	}
	second = strings.Repeat(" ", ansi.StringWidth(lead)) + strings.Join(append(moved, second), gap)
	return [2]string{ansi.Truncate(first, w, "…"), ansi.Truncate(second, w, "…")}
}

// LetterRow renders letter h, numbered ref (padded by the caller), in one line w cells wide:
// unread mark, number, time, who wrote to whom indented depth levels, files, and the number of
// the letter it answers ("": none shown).
func LetterRow(h api.Header, ref, answers string, depth int, sh Shortener, now time.Time, w int, st Styles) string {
	mark := " "
	if !h.Read {
		mark = unreadMark
	}
	dir := strings.Repeat(treeIndent, min(max(depth, 0), maxTreeDepth)) + Direction(h, sh)
	if outgoing(h, sh) {
		dir = st.Outgoing.Render(dir)
	}
	row := mark + " " + ref + gap + fit(LetterTime(h.CreatedAt, now), letterTimeWidth) + gap + dir
	if h.AttachmentCount > 0 {
		row += gap + st.Label.Render(fmt.Sprintf("%d %s", h.AttachmentCount, plural(h.AttachmentCount, "file")))
	}
	if answers != "" {
		row += gap + st.Label.Render("answers "+answers)
	}
	if !h.Read {
		row = st.Unread.Render(row)
	}
	return ansi.Truncate(row, w, "…")
}

// RowTime is the local time of a letter of today, the date of an older one this year, the month
// and year of an earlier one.
func RowTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("Jan 02")
	}
	return t.Format("Jan 2006")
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

// ThreadState is what a person needs to know of thread t's state: closed, taken by whom, or, for
// a request, open: it waits for an answer until someone closes it. An info thread nobody closed
// or took has no state, since nothing waits on it.
func ThreadState(t Thread, sh Shortener) string {
	switch {
	case t.Closed:
		return "closed"
	case t.TakenBy != "":
		return "taken by " + sh.Short(line(t.TakenBy))
	case t.Request:
		return "open"
	}
	return ""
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

// InboxRow renders letter h, numbered ref (padded by the caller), in one line w cells wide: unread
// mark, number, date and time, the folder when folder is not empty (made safe and padded by the
// caller), who
// wrote to whom in a column dirWidth wide, the subject, its files when it has any, and whether its
// thread is closed or taken.
func InboxRow(h api.Header, ref, folder string, dirWidth int, sh Shortener, now time.Time, w int, st Styles) string {
	mark := " "
	if !h.Read {
		mark = unreadMark
	}
	dir := fit(Direction(h, sh), dirWidth)
	if outgoing(h, sh) {
		dir = st.Outgoing.Render(dir)
	}
	// a narrow row keeps its subject: the date or time alone, as the threads show it
	when := fit(LetterTime(h.CreatedAt, now), letterTimeWidth)
	if w < narrowInboxWidth {
		when = fit(RowTime(h.CreatedAt, now), timeWidth)
	}
	row := mark + " " + ref + gap + when + gap
	if folder != "" {
		row += st.Label.Render(folder) + gap
	}
	row += dir + gap
	// The files and the thread's state come after the subject, which is cut first so they show.
	suffix := ""
	if h.AttachmentCount > 0 {
		suffix += gap + st.Label.Render(fmt.Sprintf("%d %s", h.AttachmentCount, plural(h.AttachmentCount, "file")))
	}
	switch {
	case h.Closed:
		suffix += gap + st.Closed.Render("closed")
	case h.TakenBy != "":
		suffix += gap + st.Label.Render("taken by "+sh.Short(line(h.TakenBy)))
	}
	room := max(w-ansi.StringWidth(row)-ansi.StringWidth(suffix), minInboxSubjectWidth)
	row += ansi.Truncate(line(h.Subject), room, "…") + suffix
	if !h.Read {
		row = st.Unread.Render(row)
	}
	return ansi.Truncate(row, w, "…")
}

// Ref is the number of letter id of team as a person types it: "47" when they have one account,
// "acme#47" when they have several.
func Ref(team string, id int64, withTeam bool) string {
	if withTeam && team != "" {
		return team + "#" + fmt.Sprint(id)
	}
	return fmt.Sprint(id)
}

// PadRefs right-aligns refs to the widest, so the columns after them line up.
func PadRefs(refs []string) []string {
	width := 0
	for _, r := range refs {
		width = max(width, ansi.StringWidth(r))
	}
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = fitRight(r, width)
	}
	return out
}
