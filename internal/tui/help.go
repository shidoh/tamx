package tui

import "strings"

// shortHints is the last line of the mail tab; ? shows every key.
const shortHints = "enter open  esc back  / search  c compose  r reply  t thread  ? help  q quit"

// adminShortHints is shortHints without the search, which would not fit 80 columns beside
// mailTabHint.
const adminShortHints = "enter open  esc back  c compose  r reply  t thread  ? help  q quit"

// helpKeyWidth is the key column of the help screen.
const helpKeyWidth = 12

// helpKeys are the keys of the mail tab with what they do, as the help screen lists them.
var helpKeys = [][2]string{
	{"↑ ↓  k j", "Move in the focused pane; in an open letter, scroll it"},
	{"tab", "Switch focus between the list and the folders"},
	{"enter", "Open the folder, thread or letter under the cursor"},
	{"esc", "Back: letter to list, thread or search to where it was opened"},
	{"/", "Search every folder for letters with all the words typed"},
	{"t", "Show the thread of the letter (or the thread under the cursor)"},
	{"a", "Attachments of the open letter; enter there saves the letter and its files"},
	{"c", "Write a new letter"},
	{"r / R", "Reply to everyone / only to the sender of the open letter"},
	{"d", "Delete your copy of the letter (asks y/N)"},
	{"D", "Delete the letter for everyone (administrators, group managers)"},
	{"m", "Move the letter to a folder"},
	{"M", "Mute the sender, the group or the thread"},
	{"x", "Close the thread, with an optional note; on a closed one, reopen it (asks y/N)"},
	{"A", "Switch to the next account"},
	{"2 / 1", "Admin tab / back to the mail (administrators)"},
	{"?", "Show or hide this help"},
	{"q  ctrl+c", "Quit"},
}

// helpPane renders the key list in h lines w cells wide, borders included.
func (a app) helpPane(w, h int) string {
	inner, rows := max(w-borderCells, 1), max(h-borderCells, 0)
	lines := []string{fit("Keys (any key closes)", inner)}
	if len(helpKeys)+len(lines) < rows {
		lines = append(lines, "")
	}
	for _, k := range helpKeys {
		lines = append(lines, fit(fit(k[0], helpKeyWidth)+k[1], inner))
	}
	return paneStyle.Render(strings.Join(padRows(lines, rows, inner)[:rows], "\n"))
}
