package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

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
)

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
	return app{opts: o}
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
	mail := a.opts.Accounts[0].Mail
	return func() tea.Msg {
		ctx, cancel := a.call()
		defer cancel()
		me, err := mail.Me(ctx)
		return meMsg{me: me, err: err}
	}
}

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
	case tea.KeyPressMsg:
		if msg.String() == "q" || msg.String() == "ctrl+c" {
			return a, tea.Quit
		}
	}
	return a, nil
}

func (a app) View() tea.View {
	lines := []string{a.header()}
	if a.status != "" {
		lines = append(lines, a.status)
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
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
