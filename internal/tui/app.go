package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/safetext"
)

const (
	// apiTimeout bounds one API call, as in the CLI.
	apiTimeout = 60 * time.Second
	// maxNameRunes caps a server-sourced name in the header.
	maxNameRunes = 64
	// maxStatusRunes caps the status line, which may quote server text.
	maxStatusRunes = 300
	// defaultWidth and defaultHeight lay the screen out until the terminal tells its size.
	defaultWidth  = 80
	defaultHeight = 24
	// chromeLines are the screen lines outside the panes: header, status line, key hints.
	chromeLines = 3
	// borderCells is what a pane border takes from a side, and from top plus bottom.
	borderCells = 2
	// keyHints is the last line of the screen.
	keyHints = "tab pane  ↑↓ move  enter open  q quit"
)

// focus is the pane the arrow keys move in.
type focus int

const (
	focusList focus = iota
	focusFolders
)

var paneStyle = lipgloss.NewStyle().Border(lipgloss.NormalBorder())

// meMsg carries the answer to /me of the current account.
type meMsg struct {
	me  api.Me
	err error
}

// app is the root model.
type app struct {
	opts   Options
	me     *api.Me // nil until /me answers
	status string
	// listConn says why the last load of the list failed and countConn why the last count or
	// rules load did; each is empty once its own request succeeds.
	listConn, countConn string
	width, height       int
	focus               focus

	rules  api.RuleList
	seen   []api.Header // one header per folder met in letters
	folder string
	// folderAt is the folder under the folder pane's cursor.
	folderAt string
	counts   map[string]int
	// countedAt is when every folder was last counted.
	countedAt time.Time

	list   api.MessageList
	cursor int
	// loadSeq numbers the loads of the list; only the answer to the latest one is shown.
	loadSeq int
	// loaded tells whether the open folder has loaded once; maxID is the highest id it showed.
	loaded bool
	maxID  int64
	// fresh are the ids of letters that came in while the folder was open.
	fresh map[int64]bool
	// loading and counting are true while such a request is under way; a tick skips it then.
	loading, counting bool
}

// New returns the root model of the TUI.
func New(o Options) tea.Model {
	if o.Poll == 0 {
		o.Poll = DefaultPoll
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Context == nil {
		o.Context = context.Background()
	}
	// Init loads the folder and, after the rules, every counter.
	return app{opts: o, folder: inboxFolder, folderAt: inboxFolder, loading: true, counting: true}
}

// Run shows the TUI until the person quits or ctx is cancelled.
func Run(ctx context.Context, o Options) error {
	if len(o.Accounts) == 0 {
		return errors.New("no accounts configured")
	}
	o.Context = ctx
	_, err := tea.NewProgram(New(o), tea.WithContext(ctx)).Run()
	return err
}

func (a app) Init() tea.Cmd {
	if len(a.opts.Accounts) == 0 {
		return nil
	}
	mail := a.mail()
	loadMe := func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		me, err := mail.Me(ctx)
		return meMsg{me: me, err: err}
	}
	return tea.Batch(loadMe, a.loadRules(), a.loadView(), a.nextTick())
}

// mail is the mailbox of the open account.
func (a app) mail() Mailbox { return a.opts.Accounts[0].Mail }

// call returns the context of one API call: bounded by apiTimeout, ended with Options.Context.
func (a app) call() (context.Context, context.CancelFunc) {
	return context.WithTimeout(a.opts.Context, apiTimeout)
}

func (a app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case meMsg:
		if msg.err != nil {
			a.status = safetext.Line(msg.err.Error(), maxStatusRunes)
			return a, nil
		}
		me := msg.me
		a.me, a.status = &me, ""
	case rulesMsg:
		return a.onRules(msg)
	case listLoadedMsg:
		return a.onListLoaded(msg), nil
	case countsMsg:
		return a.onCounts(msg), nil
	case tickMsg:
		return a.onTick()
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		return a.onKey(msg)
	}
	return a, nil
}

func (a app) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return a, tea.Quit
	case "tab":
		if a.focus == focusList {
			a.focus = focusFolders
		} else {
			a.focus = focusList
		}
	case "up", "k":
		return a.moveCursor(-1), nil
	case "down", "j":
		return a.moveCursor(1), nil
	case "enter":
		if a.focus == focusFolders {
			folders := a.folders()
			return a.enterFolder(folders[a.folderCursor(folders)])
		}
	}
	return a, nil
}

// moveCursor moves the cursor of the focused pane by d, staying within it.
func (a app) moveCursor(d int) app {
	if a.focus == focusFolders {
		folders := a.folders()
		a.folderAt = folders[clamp(a.folderCursor(folders)+d, len(folders))]
	} else {
		a.cursor = clamp(a.cursor+d, len(a.list.Messages))
	}
	return a
}

// clamp keeps i within [0, n).
func clamp(i, n int) int { return max(min(i, n-1), 0) }

func (a app) View() tea.View {
	w, h := a.size()
	lines := []string{a.header()}
	lines = append(lines, strings.Split(a.panes(w, h-chromeLines), "\n")...)
	lines = append(lines, a.statusLine(), keyHints)
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

// size is the terminal size, a default until the terminal tells it.
func (a app) size() (int, int) {
	if a.width <= 0 || a.height <= 0 {
		return defaultWidth, defaultHeight
	}
	return a.width, a.height
}

// panes renders the folder pane (on a wide enough terminal) and the letter list in h lines.
func (a app) panes(w, h int) string {
	rows := max(h-borderCells, 0)
	listWidth := w - borderCells
	if w < minWidthForFolders {
		return paneStyle.Render(strings.Join(a.listPane(rows, max(listWidth, 1)), "\n"))
	}
	listWidth -= folderPaneWidth + borderCells
	return lipgloss.JoinHorizontal(lipgloss.Top,
		paneStyle.Render(strings.Join(a.folderPane(rows), "\n")),
		paneStyle.Render(strings.Join(a.listPane(rows, listWidth), "\n")))
}

// statusLine joins what went wrong: the account's /me, then the last list load, then the
// last count, the same failure shown once.
func (a app) statusLine() string {
	var parts []string
	for _, s := range []string{a.status, a.listConn, a.countConn} {
		if s != "" && !slices.Contains(parts, s) {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " · ")
}

// header names the signed-in user once /me answered, the account until then.
func (a app) header() string {
	switch {
	case a.me != nil:
		return "tamx · " + safetext.Line(a.me.Name, maxNameRunes) + "@" + safetext.Line(a.me.Team, maxNameRunes)
	case len(a.opts.Accounts) > 0:
		return "tamx · " + a.opts.Accounts[0].Name
	default:
		return "tamx"
	}
}
