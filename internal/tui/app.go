package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/localstore"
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
	// minListPaneHeight is the list pane's height, borders included, above an open letter.
	minListPaneHeight = 4
	// minSplitHeight is the pane height below which an open letter and the list do not share
	// the screen: the focused one of them is shown.
	minSplitHeight = 8
)

// adminTab names the Admin tab in the tab bar of an account whose user is an administrator.
const adminTab = "Admin"

// focus is the pane the arrow keys move in.
type focus int

const (
	focusList focus = iota
	focusFolders
	focusLetter
	focusAttachments
)

var paneStyle = lipgloss.NewStyle().Border(lipgloss.NormalBorder())

// meMsg carries the answer to /me of the current account.
type meMsg struct {
	gen int
	me  api.Me
	err error
}

// app is the root model.
type app struct {
	opts Options
	// cur indexes the open account in opts.Accounts; gen counts the switches, and an answer
	// that carries an older gen is for an account that is no longer open and is dropped.
	cur, gen int
	me       *api.Me // nil until /me answers
	// meLoading is true while /me is under way; a tick asks it again while me is nil.
	meLoading bool
	// rulesFailed tells that the last load of the rules failed; the next count of every
	// folder loads them again.
	rulesFailed bool
	status      string
	// listConn says why the last load of the list failed and countConn why the last count or
	// rules load did; each is empty once its own request succeeds.
	listConn, countConn string
	// letterConn says why opening, paging the thread of or marking read a letter failed.
	letterConn string
	// actionConn is the server's refusal of the last delete, move or mute; the next key clears it.
	actionConn    string
	width, height int
	focus         focus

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
	// returnTo is the letter (or thread) the cursor goes back to once the folder a thread was
	// opened from has loaded, 0 when none.
	returnTo int64
	// help is true while the full list of keys is shown.
	help bool
	// threads are the rows of the Threads view; list then holds the newest letter of each.
	threads []human.Thread
	// loadSeq numbers the loads of the list; only the answer to the latest one is shown.
	loadSeq int
	// loaded tells whether the open folder has loaded once; maxID is the highest id it showed.
	loaded bool
	maxID  int64
	// fresh are the ids of letters that came in while the folder was open.
	fresh map[int64]bool
	// loading and counting are true while such a request is under way; a tick skips it then.
	loading, counting bool

	// open is the letter shown below the list, nil until one is opened; opening is the id of
	// the letter asked for last.
	open    *openLetter
	opening int64
	// prompt is the question open on the status line, nil when none.
	prompt *prompt
	// compose is the letter being written, nil when none; it takes every key while open.
	compose *composeForm
	// drafts keeps the unfinished letters on disk, nil when there is no folder for them.
	drafts *localstore.Drafts
	// notice tells how the last thing done went (a letter sent); the next key clears it.
	notice string
	// execProcess runs the editor with the terminal handed over: tea.ExecProcess.
	execProcess func(*exec.Cmd, tea.ExecCallback) tea.Cmd
	// tab is the tab shown and adm the state of the Admin tab.
	tab tab
	adm adminView
	// adminChanges counts the admin changes under way; A waits for them.
	adminChanges int
	// threadView is the thread shown in place of the list (folder threadFolder), nil when none.
	threadView *threadView
	// search is the search shown in place of the list (folder searchFolder), or the one the shown
	// thread was opened from; nil when none.
	search *searchView
	// viewSeq numbers the views shown in place of the list; a thread asked for in an earlier one
	// is not shown.
	viewSeq int
	// watchAfter is where the watch of new letters goes on once watchStarted; watchLive tells
	// that its last request answered, so ticks may reload less often. refreshedAt is when the
	// view was last reloaded.
	watchAfter   int64
	watchStarted bool
	watchLive    bool
	refreshedAt  time.Time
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
	if o.Getenv == nil {
		o.Getenv = os.Getenv
	}
	if o.DraftDelay == 0 {
		o.DraftDelay = DefaultDraftDelay
	}
	var drafts *localstore.Drafts
	if o.DraftDir != "" {
		drafts = localstore.NewDrafts(o.DraftDir)
	}
	start := o.StartFolder
	if start == "" {
		start = threadsView
	}
	// Init loads the folder and, after the rules, every counter.
	return app{opts: o, folder: start, folderAt: start, loading: true, counting: true,
		meLoading: true, execProcess: tea.ExecProcess, drafts: drafts}
}

// Run shows the TUI until the person quits or ctx is cancelled.
func Run(ctx context.Context, o Options) error {
	if len(o.Accounts) == 0 {
		return errors.New("no accounts configured")
	}
	o.Context = ctx
	final, err := tea.NewProgram(New(o), tea.WithContext(ctx)).Run()
	keepLetter(final)
	return err
}

func (a app) Init() tea.Cmd {
	if len(a.opts.Accounts) == 0 {
		return nil
	}
	return tea.Batch(a.loadMe(), a.loadRules(), a.loadView(), a.nextTick(), a.nextWatch())
}

// loadMe asks /me of the open account.
func (a app) loadMe() tea.Cmd {
	mail, gen := a.mail(), a.gen
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		me, err := mail.Me(ctx)
		return meMsg{gen: gen, me: me, err: err}
	}
}

// account is the open account.
func (a app) account() Account { return a.opts.Accounts[a.cur] }

// mail is the mailbox of the open account.
func (a app) mail() Mailbox { return a.account().Mail }

// msgGen is the generation an answer was asked in; ok is false for a message that is not one.
// Every message that answers a call for the open account must carry its gen and be listed
// here, or an answer for an account no longer open would be shown.
func msgGen(msg tea.Msg) (gen int, ok bool) {
	switch m := msg.(type) {
	case meMsg:
		return m.gen, true
	case rulesMsg:
		return m.gen, true
	case listLoadedMsg:
		return m.gen, true
	case countsMsg:
		return m.gen, true
	case letterMsg:
		return m.gen, true
	case threadMsg:
		return m.gen, true
	case threadOpenedMsg:
		return m.gen, true
	case savedMsg:
		return m.gen, true
	case actionMsg:
		return m.gen, true
	case directoryMsg:
		return m.gen, true
	case sentMsg:
		return m.gen, true
	case editedMsg:
		return m.gen, true
	case adminLoadedMsg:
		return m.gen, true
	case adminDoneMsg:
		return m.gen, true
	case watchMsg:
		return m.gen, true
	case watchStartMsg:
		return m.gen, true
	case draftFoundMsg:
		return m.gen, true
	case draftTickMsg:
		return m.gen, true
	case draftSavedMsg:
		return m.gen, true
	case draftRemovedMsg:
		return m.gen, true
	}
	return 0, false
}

// switchAccount opens the next account in config order with a clean view: Inbox, nothing
// marked new, no letter, prompt or notice. Answers still on their way for the previous account
// are dropped by their generation. The tick chain goes on as it is.
func (a app) switchAccount() (app, tea.Cmd) {
	next := New(a.opts).(app)
	next.cur, next.gen = (a.cur+1)%len(a.opts.Accounts), a.gen+1
	next.width, next.height, next.execProcess = a.width, a.height, a.execProcess
	next.loadSeq = a.loadSeq + 1
	next.drafts = a.drafts // one store, so that file work of the previous account keeps its order
	return next, tea.Batch(next.loadMe(), next.loadRules(), next.loadView(), next.nextWatch())
}

// call returns the context of one API call: bounded by apiTimeout, ended with Options.Context.
func (a app) call() (context.Context, context.CancelFunc) {
	return context.WithTimeout(a.opts.Context, apiTimeout)
}

func (a app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if gen, ok := msgGen(msg); ok && gen != a.gen {
		return a, nil
	}
	switch msg := msg.(type) {
	case meMsg:
		a.meLoading = false
		if msg.err != nil {
			a.status = connStatus(msg.err)
			return a, nil
		}
		me := msg.me
		a.me, a.status = &me, ""
		return a.lookForDraft()
	case rulesMsg:
		return a.onRules(msg)
	case listLoadedMsg:
		return a.onListLoaded(msg), nil
	case countsMsg:
		return a.onCounts(msg), nil
	case letterMsg:
		a = a.onLetter(msg)
		return a, a.loadWholeThread(msg.id)
	case threadMsg:
		return a.onThread(msg), nil
	case threadOpenedMsg:
		return a.onThreadOpened(msg), nil
	case savedMsg:
		return a.onSaved(msg), nil
	case actionMsg:
		return a.onAction(msg)
	case directoryMsg:
		return a.onDirectory(msg), nil
	case sentMsg:
		return a.onSent(msg)
	case adminLoadedMsg:
		return a.onAdminLoaded(msg), nil
	case adminDoneMsg:
		return a.onAdminDone(msg)
	case editedMsg:
		return a.letterUpdate(func(a app) (app, tea.Cmd) { return a.onEdited(msg), nil })
	case draftFoundMsg:
		return a.onDraftFound(msg)
	case draftTickMsg:
		return a.onDraftTick(msg)
	case draftSavedMsg:
		return a.onDraftSaved(msg)
	case draftRemovedMsg:
		return a.onDraftRemoved(msg), nil
	case tea.PasteMsg:
		if a.prompt != nil && a.prompt.kind == promptSearch && a.compose == nil {
			return a.onSearchPaste(msg), nil
		}
		return a.letterUpdate(func(a app) (app, tea.Cmd) { return a.onPaste(msg), nil })
	case tickMsg:
		return a.onTick()
	case watchMsg:
		return a.onWatch(msg)
	case watchStartMsg:
		return a, a.watchMail()
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		return a.onKey(msg)
	}
	return a, nil
}

func (a app) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := keyOf(msg)
	a.notice, a.actionConn = "", ""
	if a.compose != nil {
		return a.letterUpdate(func(a app) (app, tea.Cmd) { return a.composeKey(msg) })
	}
	if a.prompt != nil {
		return a.promptKey(msg)
	}
	if a.tab == tabAdmin {
		return a.adminKey(msg)
	}
	if a.help {
		a.help = false
		return a, nil
	}
	switch {
	case k == "?":
		a.help = true
		return a, nil
	case k == "2" && a.isAdmin():
		return a.openAdminTab()
	case k == "A" && len(a.opts.Accounts) > 1:
		if a, ok := a.switchAllowed(); !ok {
			return a, nil
		}
		return a.switchAccount()
	case k == "c":
		return a.newLetter()
	case k == "/":
		a.prompt = &prompt{kind: promptSearch}
		return a, nil
	case (k == "r" || k == "R") && a.open != nil:
		return a.reply(k == "r")
	case (k == "t" || (k == "enter" && a.focus == focusList)) && a.folder == threadsView:
		return a.openThreadAt(a.cursor)
	case k == "t":
		return a.showThread()
	case k == "esc" && a.focus == focusList && a.threadView != nil:
		return a.leaveThread()
	case k == "esc" && a.focus == focusList && a.search != nil:
		return a.leaveSearch()
	}
	if k == "x" {
		if m, ok := a.closeKey(); ok {
			return m, nil
		}
	}
	if isActionKey(k) {
		if m, cmd, ok := a.actionKey(k); ok {
			return m, cmd
		}
	}
	if a.focus == focusLetter || a.focus == focusAttachments || k == "a" {
		if m, cmd, ok := a.letterKey(k); ok {
			return m, cmd
		}
	}
	switch k {
	case "q", "ctrl+c":
		return a, tea.Quit
	case "esc":
		a.focus = focusList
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
		switch a.focus {
		case focusFolders:
			folders := a.folders()
			return a.enterFolder(folders[a.folderCursor(folders)])
		case focusList:
			return a.openSelected()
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
	hints, panes := a.hints(), a.panes
	switch {
	case a.compose != nil:
		panes = a.composePane
	case a.tab == tabAdmin:
		panes = a.adminPane
	case a.help:
		panes = a.helpPane
	}
	lines = append(lines, strings.Split(panes(w, h-chromeLines), "\n")...)
	lines = append(lines, a.statusLine(), hints)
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

// panes renders the folder pane (on a wide enough terminal) and, beside it, the letter list
// with the open letter below it, in h lines.
func (a app) panes(w, h int) string {
	main := a.mainColumn(mainWidth(w), h)
	if w < minWidthForFolders {
		return main
	}
	return lipgloss.JoinHorizontal(lipgloss.Top,
		paneStyle.Render(strings.Join(a.folderPane(max(h-borderCells, 0)), "\n")), main)
}

// mainWidth is the width inside the borders of the list and letter panes on a screen w cells
// wide.
func mainWidth(w int) int {
	if w < minWidthForFolders {
		return max(w-borderCells, 1)
	}
	return w - folderPaneWidth - 2*borderCells
}

// mainColumn renders the letter list and the open letter, w cells wide inside the borders, in
// h lines.
func (a app) mainColumn(w, h int) string {
	pane := func(lines []string) string { return paneStyle.Render(strings.Join(lines, "\n")) }
	listHeight, letterHeight := a.mainHeights(h)
	switch {
	case letterHeight == 0:
		return pane(a.listPane(max(listHeight-borderCells, 0), w))
	case listHeight == 0:
		return pane(a.letterPane(max(letterHeight-borderCells, 0), w))
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		pane(a.listPane(listHeight-borderCells, w)),
		pane(a.letterPane(letterHeight-borderCells, w)))
}

// mainHeights split h lines between the list and the open letter, borders included; on a short
// screen only the one with focus is shown and the other gets zero.
func (a app) mainHeights(h int) (list, letter int) {
	letterFocused := a.focus == focusLetter || a.focus == focusAttachments
	switch {
	case a.open == nil, h < minSplitHeight && !letterFocused:
		return h, 0
	case h < minSplitHeight:
		return 0, h
	}
	list = max(h/3, minListPaneHeight)
	return list, h - list
}

// statusLine joins what went wrong: the account's /me, then the last list load, then the
// last count, the same failure shown once.
func (a app) statusLine() string {
	if a.compose != nil {
		if q := a.compose.question(a.lineWidth()); q != "" {
			return q
		}
	}
	if a.prompt != nil {
		return a.promptLine()
	}
	if a.tab == tabAdmin && a.adm.prompt != nil {
		return a.adminPromptLine()
	}
	shown := []string{a.notice, a.status, a.listConn, a.countConn, a.letterConn, a.actionConn}
	if a.tab == tabAdmin {
		shown = append(shown, a.adm.conn)
	}
	var parts []string
	for _, s := range shown {
		if s != "" && !slices.Contains(parts, s) {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " · ")
}

// header names the signed-in user once /me answered, the account until then.
func (a app) header() string {
	h := "tamx"
	switch {
	case a.me != nil:
		h += " · " + safetext.Line(a.me.Name, maxNameRunes) + "@" + safetext.Line(a.me.Team, maxNameRunes)
	case len(a.opts.Accounts) > 0:
		h += " · " + a.account().Name
	}
	if len(a.opts.Accounts) > 1 {
		h += " ▾"
	}
	if len(a.opts.Accounts) > 0 {
		h += "  " + a.tabBar()
	}
	return h
}
