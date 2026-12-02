package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/shidoh/tamx/internal/api"
)

// Folders every account has, in the order the pane shows them; feedFolder is the TUI's own
// view of every folder and the sent letters and goes last.
const (
	inboxFolder   = "Inbox"
	archiveFolder = "Archive"
	mutedFolder   = "Muted"
	sentFolder    = "Sent"
	feedFolder    = "Feed"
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

// folderNames lists Inbox, Archive, Muted and Sent, then the other folders rules file into
// or letters were seen in, sorted, each once, and Feed last.
func folderNames(rules api.RuleList, seen []api.Header) []string {
	fixed := []string{inboxFolder, archiveFolder, mutedFolder, sentFolder}
	known := map[string]bool{feedFolder: true}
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
	return append(append(fixed, extra...), feedFolder)
}

// countedFolders are the folders with an unread counter: all but Sent and Feed.
func countedFolders(folders []string) []string {
	var out []string
	for _, f := range folders {
		if f != sentFolder && f != feedFolder {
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

// folderPane renders rows lines of the folder pane: the current folder reversed, the cursor
// marked while the pane has focus, unread counters on the right.
func (a app) folderPane(rows int) []string {
	folders := a.folders()
	top := scrollTop(a.folderCursor, rows, len(folders))
	var out []string
	for i := top; i < len(folders) && len(out) < rows; i++ {
		f := folders[i]
		count := ""
		if n := a.counts[f]; n > 0 {
			count = fmt.Sprint(n)
		}
		row := cursorMark(a.focus == focusFolders && i == a.folderCursor) +
			fit(safeLine(f), folderPaneWidth-len(cursorMark(false))-countWidth-1) +
			fmt.Sprintf("%*s ", countWidth, count)
		if f == a.folder {
			row = currentFolderStyle.Render(row)
		}
		out = append(out, row)
	}
	return padRows(out, rows, folderPaneWidth)
}

// enterFolder opens folder f: its letters load, every counter refreshes, new marks are forgotten.
func (a app) enterFolder(f string) (app, tea.Cmd) {
	if f == a.folder {
		return a, nil
	}
	a.folder = f
	a.list, a.cursor = api.MessageList{}, 0
	a.loaded, a.maxID, a.fresh = false, 0, nil
	a.loading, a.counting = true, true
	a.countedAt = a.opts.Now()
	return a, tea.Batch(a.loadView(), a.countUnread(countedFolders(a.folders())))
}

// padRows fills rows up to n lines of width w.
func padRows(rows []string, n, w int) []string {
	for len(rows) < n {
		rows = append(rows, strings.Repeat(" ", w))
	}
	return rows
}
