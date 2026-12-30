package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	// listLimit is how many letters of the open folder one load shows.
	listLimit = 50
	// unreadMark starts the row of an unread letter.
	unreadMark = "●"
	// maxFieldRunes caps a server-sourced field before it is fitted to its column.
	maxFieldRunes = 200
)

var newLetterStyle = lipgloss.NewStyle().Bold(true)

// listPane renders rows lines of the letter list, each w cells wide, under its title if it has one
// and there is room for both.
func (a app) listPane(rows, w int) []string {
	if title := a.listTitle(w); title != "" && rows > 1 {
		return append([]string{title}, a.listRows(rows-1, w)...)
	}
	return a.listRows(rows, w)
}

// listRows renders rows lines of the letters, each w cells wide.
func (a app) listRows(rows, w int) []string {
	letters := a.list.Messages
	if a.folder == threadsView && a.loaded && len(letters) > 0 {
		return a.threadsPane(rows, w)
	}
	if !a.loaded || len(letters) == 0 {
		return padRows([]string{fit(a.emptyList(), w)}, rows, w)[:rows]
	}
	if a.threadView != nil {
		return a.threadPane(rows, w)
	}
	return a.folderRows(rows, w)
}

// folderRows renders rows lines of a folder or the Feed, each w cells wide, as tamx inbox prints
// them on a terminal: number, time, the folder in the Feed and a search, who wrote to whom, subject, files and
// the thread's state. The cursor row is highlighted while the list has focus and keeps its mark
// otherwise; letters that came in while the folder was open are bold.
func (a app) folderRows(rows, w int) []string {
	letters := a.list.Messages
	refs := make([]string, len(letters))
	var addrs []string
	for i, h := range letters {
		refs[i] = human.Ref("", h.ID, false)
		addrs = append(addrs, human.LetterAddresses(h)...)
	}
	refs = human.PadRefs(refs)
	sh, st, now := human.NewShortener(addrs).WithSelf(a.myName()), human.NewStyles(), a.opts.Now()
	// Bold marks the letters that came in while the folder was open; unread ones have their ●.
	st.Unread = lipgloss.NewStyle()
	inner := w - ansi.StringWidth(cursorMark(false))
	dirWidth := human.DirectionWidth(letters, sh, inner)
	var out []string
	top := scrollTop(a.cursor, rows, len(letters))
	for i := top; i < len(letters) && len(out) < rows; i++ {
		h := letters[i]
		folder := ""
		if a.folder == feedView || a.folder == searchFolder {
			folder = fit(folderLabel(h.Folder), min(folderColumnWidth, inner/6))
		}
		row := fit(cursorMark(i == a.cursor)+human.InboxRow(h, refs[i], folder, dirWidth, sh, now, inner, st), w)
		switch {
		case i == a.cursor && a.focus == focusList:
			// whole row: its own colours would end the reverse; a new letter stays bold
			row = st.Selected.Bold(a.fresh[h.ID]).Render(ansi.Strip(row))
		case a.fresh[h.ID]:
			row = newLetterStyle.Render(ansi.Strip(row))
		}
		out = append(out, row)
	}
	return padRows(out, rows, w)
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
