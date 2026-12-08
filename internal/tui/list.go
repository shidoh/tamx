package tui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	// listLimit is how many letters of the open folder one load shows.
	listLimit = 50
	// unreadMark starts the row of an unread letter.
	unreadMark = "●"
	// maxFieldRunes caps a server-sourced field before it is fitted to its column.
	maxFieldRunes = 200
	// senderWidth and recipientsWidth are the list columns of the sender and the recipients;
	// on a narrow list they shrink to a fifth and a sixth of its width.
	senderWidth     = 16
	recipientsWidth = 14
)

var newLetterStyle = lipgloss.NewStyle().Bold(true)

// listPane renders rows lines of the letter list, each w cells wide.
func (a app) listPane(rows, w int) []string {
	letters := a.list.Messages
	if a.folder == threadsView && a.loaded && len(letters) > 0 {
		return a.threadsPane(rows, w)
	}
	switch {
	case !a.loaded:
		return padRows([]string{fit("loading…", w)}, rows, w)[:rows]
	case len(letters) == 0:
		return padRows([]string{fit("(no letters)", w)}, rows, w)[:rows]
	}
	now := a.opts.Now()
	var out []string
	var depths map[int64]int
	if a.threadView != nil {
		out = append(out, fit(a.threadTitle(), w))
		depths = a.threadDepths()
	}
	letterRows := rows - len(out)
	top := scrollTop(a.cursor, letterRows, len(letters))
	for i := top; i < len(letters) && len(out) < rows; i++ {
		h := letters[i]
		mark := cursorMark(a.focus == focusList && i == a.cursor)
		row := fit(mark+letterRow(h, now, w-ansi.StringWidth(mark), a.folder == feedView), w)
		if a.threadView != nil {
			row = fit(mark+a.threadRow(h, now, depths[h.ID]), w)
		}
		if a.fresh[h.ID] {
			row = newLetterStyle.Render(row)
		}
		out = append(out, row)
	}
	return padRows(out, rows, w)
}

// letterRow is one letter in a list w cells wide: unread mark, time, sender, → recipients,
// [closed] for a closed thread, subject; a Feed row (withFolder) names the folder after the time.
func letterRow(h api.Header, now time.Time, w int, withFolder bool) string {
	mark := " "
	if !h.Read {
		mark = unreadMark
	}
	folder := ""
	if withFolder {
		folder = fit(safeLine(h.Folder), min(folderColumnWidth, w/6)) + " "
	}
	closed := ""
	if h.Closed {
		closed = "[closed] "
	}
	if h.TakenBy != "" {
		closed += "[taken: " + safeLine(h.TakenBy) + "] "
	}
	return mark + " " + fit(rowTime(h.CreatedAt, now), len("Jan 02")) + " " + folder +
		fit(safeLine(h.From), min(senderWidth, w/5)) + " → " + fit(recipients(h), min(recipientsWidth, w/6)) + " " +
		closed + safeLine(h.Subject)
}

// rowTime is the local time of a letter of today, the date of an older one.
func rowTime(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("Jan 02")
}

// recipients are the addressees as the sender wrote them; an old server sends only the groups.
func recipients(h api.Header) string {
	to := h.To
	if len(to) == 0 {
		to = h.Groups
	}
	return safeLine(strings.Join(to, ", "))
}

// safeLine makes a server-sourced field one safe line.
func safeLine(s string) string { return safetext.Line(s, maxFieldRunes) }

// fit cuts s to w cells (an ellipsis marks the cut) and pads it with spaces to w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

// fitRight cuts s to w cells and pads it on the left to w, for a number in a column.
func fitRight(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)) + s
}

// cursorMark starts a row; it points at the row under the cursor.
func cursorMark(on bool) string {
	if on {
		return "› "
	}
	return "  "
}

// scrollTop is the first of n items to show in rows lines so that the cursor is visible.
func scrollTop(cursor, rows, n int) int {
	if rows <= 0 || n <= rows {
		return 0
	}
	return min(max(cursor-rows+1, 0), n-rows)
}
