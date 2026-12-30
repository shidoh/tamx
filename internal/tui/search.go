package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/safetext"
	"github.com/shidoh/tamx/internal/store"
)

// searchFolder keys the view of the letters a search found, shown in place of the letter list.
const (
	searchFolder = "*search"
	searchLabel  = "search"
)

const (
	// maxSearchRunes caps the words typed for a search.
	maxSearchRunes = 200
	// minPromptInput is the least room, in cells, the typed words keep on the status line.
	minPromptInput = 8
)

// searchView is the search shown in place of the list, and where esc goes back to.
type searchView struct {
	query string
	from  string
	// thread is the thread shown there, nil when it was a folder.
	thread     *threadView
	fromCursor int
	// fromID is the letter (or thread) that was under the cursor there.
	fromID int64
	// open is the letter that was open there and focus the pane that had it.
	open  *openLetter
	focus focus
}

// searchWords are the words of a search as the server reads them: double quotes mean nothing.
func searchWords(s string) []string { return strings.Fields(strings.ReplaceAll(s, `"`, " ")) }

// shortWordRefusal is the server's explanation when a word is too short to search for, else empty.
func shortWordRefusal(words []string) string {
	for _, w := range words {
		if utf8.RuneCountInString(w) < store.MinSearchRunes {
			return fmt.Sprintf("search words need at least %d characters: %q", store.MinSearchRunes, w)
		}
	}
	return ""
}

// searchKey edits the words; enter searches once every word is long enough, else the prompt stays
// open with the reason. Without a word enter cancels.
func (a app) searchKey(p prompt, msg tea.KeyPressMsg) (app, tea.Cmd) {
	switch k := msg.String(); {
	case k == "enter":
		words := searchWords(p.input)
		if len(words) == 0 {
			a.prompt = nil
			return a, nil
		}
		if p.err = shortWordRefusal(words); p.err != "" {
			a.prompt = &p
			return a, nil
		}
		a.prompt = nil
		return a.startSearch(strings.Join(words, " "))
	case k == "backspace":
		if r := []rune(p.input); len(r) > 0 {
			p.input = string(r[:len(r)-1])
		}
		p.err = ""
	case msg.Text != "":
		p = p.typedSearch(msg.Text)
	}
	a.prompt = &p
	return a, nil
}

// typedSearch adds s to the words of the search.
func (p prompt) typedSearch(s string) prompt {
	r := []rune(p.input + s)
	p.input, p.err = string(r[:min(len(r), maxSearchRunes)]), ""
	return p
}

// onSearchPaste pastes into the search prompt, as one line.
func (a app) onSearchPaste(msg tea.PasteMsg) app {
	p := a.prompt.typedSearch(safetext.Line(msg.Content, maxSearchRunes))
	a.prompt = &p
	return a
}

// searchPromptLine is the search prompt w cells wide: the end of long words stays on screen, and
// so does the reason they were refused.
func searchPromptLine(p prompt, w int) string {
	const label, caret = "Search: ", "▏"
	tail := "  (enter searches, esc cancels)"
	if p.err != "" {
		tail = "  (" + safetext.Line(p.err, maxStatusRunes) + ")"
	}
	room := max(w-ansi.StringWidth(label+caret+tail), minPromptInput)
	input := safetext.Line(p.input, 0)
	if over := ansi.StringWidth(input) - room; over > 0 {
		input = ansi.TruncateLeft(input, over+1, "…")
	}
	return label + input + caret + tail
}

// startSearch shows the letters of every folder that hold every word of query in place of the
// list. A search started from the results of another, or from a thread opened there, keeps the
// way back of the first.
func (a app) startSearch(query string) (app, tea.Cmd) {
	sv := searchView{from: a.folder, thread: a.threadView, fromCursor: a.cursor, fromID: a.cursorID(),
		open: a.open, focus: a.focus}
	if a.search != nil {
		sv = *a.search
	}
	sv.query = query
	a.search, a.threadView = &sv, nil
	a.open, a.focus = nil, focusList
	return a.showView(searchFolder, 0, 0)
}

// leaveSearch goes back to the view the search started from, the cursor on the letter it was on
// and the letter that was open there open again.
func (a app) leaveSearch() (app, tea.Cmd) {
	sv := a.search
	a.search, a.threadView = nil, sv.thread
	a.open, a.focus = sv.open, sv.focus
	a, load := a.showView(sv.from, sv.fromCursor, sv.fromID)
	if a.open == nil {
		if a.focus != focusFolders {
			a.focus = focusList
		}
		return a, load
	}
	return a, tea.Batch(load, a.refreshOpen())
}

// showView empties the list and loads folder into it, the cursor on row cursor until letter
// (or thread) id is found; what was asked for in the view before is no longer awaited.
func (a app) showView(folder string, cursor int, id int64) (app, tea.Cmd) {
	a.folder, a.opening, a.listConn = folder, 0, ""
	a.list, a.cursor, a.returnTo = api.MessageList{}, cursor, id
	a.threads = nil
	a.loaded, a.maxID, a.fresh = false, 0, nil
	a.viewSeq++
	a = a.startLoad()
	return a, a.loadView()
}

// listTitle is the line above the letters, w cells wide: a search with how many letters it found,
// or a folder that holds more letters than are shown; empty for a folder shown whole.
func (a app) listTitle(w int) string {
	shown := len(a.list.Messages)
	total := max(a.list.Total, shown)
	count := fmt.Sprintf("%d %s", total, plural(total, "letter"))
	if total > shown {
		count = fmt.Sprintf("%d of %s", shown, count)
	}
	if a.folder != searchFolder {
		if total == shown {
			return ""
		}
		tail := " · " + count
		return fit(ansi.Truncate(folderLabel(a.folder), max(w-ansi.StringWidth(tail), 0), "…")+tail, w)
	}
	tail := `"`
	if a.loaded {
		tail += " · " + count
	}
	head, query := `Search "`, safetext.Line(a.search.query, maxSearchRunes)
	room := w - ansi.StringWidth(head+tail)
	title := head + ansi.Truncate(query, max(room, 0), "…") + tail
	if back := " · esc back to " + folderLabel(a.search.from); ansi.StringWidth(title+back) <= w {
		title += back
	}
	return fit(title, w)
}

// emptyList says why the list shows no letters.
func (a app) emptyList() string {
	switch searching := a.folder == searchFolder; {
	case searching && !a.loaded && a.listConn != "":
		return "(search failed)"
	case searching && !a.loaded:
		return "searching…"
	case searching:
		return "(nothing found)"
	case !a.loaded:
		return "loading…"
	}
	return "(no letters)"
}
