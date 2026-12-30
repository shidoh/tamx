package tui

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
)

// Folders every account has, in the order the pane shows them.
const (
	inboxFolder   = "Inbox"
	archiveFolder = "Archive"
	mutedFolder   = "Muted"
	sentFolder    = "Sent"
)

// feedView keys the TUI's own view of every folder and the sent letters, shown as feedLabel
// and listed last. No real folder has this name ('*' is not allowed in folder names), so a
// folder called "Feed" stays a folder of its own.
const (
	feedView  = "*feed"
	feedLabel = "Feed"
)

const (
	// folderPaneWidth is the inner width of the folder pane.
	folderPaneWidth = 18
	// minWidthForFolders is the terminal width below which the folder pane is left out.
	minWidthForFolders = 60
	// countWidth is the column of an unread counter in the folder pane.
	countWidth = 4
)

var currentFolderStyle = lipgloss.NewStyle().Reverse(true)

// folderNames lists threadsView, Inbox, Archive, Muted and Sent, then the other folders rules file into
// or letters were seen in, sorted, each once, and feedView last.
func folderNames(rules api.RuleList, seen []api.Header) []string {
	fixed := []string{inboxFolder, archiveFolder, mutedFolder, sentFolder}
	known := map[string]bool{}
	for _, f := range fixed {
		known[f] = true
	}
	var extra []string
	add := func(f string) {
		if f != "" && !known[f] {
			known[f] = true
			extra = append(extra, f)
		}
	}
	for _, r := range rules.Rules {
		add(r.Folder)
	}
	for _, h := range seen {
		add(h.Folder)
	}
	sort.Strings(extra)
	return append(append(append([]string{threadsView}, fixed...), extra...), feedView)
}

// countedFolders are the folders with an unread counter: all but Sent, feedView and threadsView.
func countedFolders(folders []string) []string {
	var out []string
	for _, f := range folders {
		if f != sentFolder && f != feedView && f != threadsView {
			out = append(out, f)
		}
	}
	return out
}

// withSeenFolders returns seen plus one header for each folder of letters not met before.
func withSeenFolders(seen, letters []api.Header) []api.Header {
	out := append([]api.Header(nil), seen...)
	known := map[string]bool{}
	for _, h := range seen {
		known[h.Folder] = true
	}
	for _, h := range letters {
		if h.Folder != "" && !known[h.Folder] {
			known[h.Folder] = true
			out = append(out, api.Header{Folder: h.Folder})
		}
	}
	return out
}

// folders lists the folders the pane shows.
func (a app) folders() []string { return folderNames(a.rules, a.seen) }

// folderLabel is how the pane names folder f.
func folderLabel(f string) string {
	switch f {
	case feedView:
		return feedLabel
	case threadsView:
		return threadsLabel
	case threadFolder:
		return threadLabel
	case searchFolder:
		return searchLabel
	}
	return safeLine(f)
}

// folderCursor is the index of the folder under the cursor; the cursor keeps to its folder
// when others sort in before it.
func (a app) folderCursor(folders []string) int {
	return max(slices.Index(folders, a.folderAt), 0)
}

// folderPane renders rows lines of the folder pane: the current folder reversed, the cursor
// marked while the pane has focus, unread counters on the right.
func (a app) folderPane(rows int) []string {
	folders := a.folders()
	cursor := a.folderCursor(folders)
	top := scrollTop(cursor, rows, len(folders))
	var out []string
	for i := top; i < len(folders) && len(out) < rows; i++ {
		f := folders[i]
		count := ""
		if n := a.counts[f]; n > 0 {
			count = fmt.Sprint(n)
		}
		mark := cursorMark(a.focus == focusFolders && i == cursor)
		row := mark + fit(folderLabel(f), folderPaneWidth-ansi.StringWidth(mark)-countWidth-1) +
			fitRight(count, countWidth) + " "
		if f == a.folder {
			row = currentFolderStyle.Render(row)
		}
		out = append(out, row)
	}
	return padRows(out, rows, folderPaneWidth)
}

// enterFolder opens folder f: its letters load, every counter refreshes, new marks are
// forgotten and an open letter is closed.
func (a app) enterFolder(f string) (app, tea.Cmd) {
	if f == a.folder {
		return a, nil
	}
	a.folder, a.threadView, a.threads, a.search = f, nil, nil, nil
	a.viewSeq++
	a.list, a.cursor, a.returnTo = api.MessageList{}, 0, 0
	a.open, a.opening = nil, 0
	a.loaded, a.maxID, a.fresh = false, 0, nil
	a = a.startLoad()
	a.counting, a.countedAt = true, a.opts.Now()
	return a, tea.Batch(a.loadView(), a.countUnread(countedFolders(a.folders())))
}

// padRows fills rows up to n lines of width w.
func padRows(rows []string, n, w int) []string {
	for len(rows) < n {
		rows = append(rows, strings.Repeat(" ", w))
	}
	return rows
}
