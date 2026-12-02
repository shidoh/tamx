package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// testDay is noon of a fixed day in the local zone, the clock of samOptions.
var testDay = time.Date(2026, time.December, 2, 12, 0, 0, 0, time.Local)

// fakeClock is a clock a test moves by hand.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time          { return c.now }
func (c *fakeClock) advance(d time.Duration) { c.now = c.now.Add(d) }

// samOptions polls every millisecond so a scheduled tick returns at once; drive holds it back.
func samOptions(mail *fakeMailbox) Options {
	clock := &fakeClock{now: testDay}
	return Options{Accounts: []Account{{Name: "work", Team: "acme", Mail: mail}}, Poll: time.Millisecond, Now: clock.Now}
}

// start runs Init and every command that follows from it, as the program loop would.
func start(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	cmd := m.Init()
	require.NotNil(t, cmd)
	m, _ = drive(t, m, cmd)
	return m
}

// send delivers msg and runs the commands that follow from it; it returns the ticks scheduled.
func send(t *testing.T, m tea.Model, msg tea.Msg) (tea.Model, int) {
	t.Helper()
	m, cmd := m.Update(msg)
	return drive(t, m, cmd)
}

// drive runs cmd as the program loop would: a batch fans out, each message goes back into the
// model and the commands it returns run in turn. A tickMsg is counted, not delivered, so the
// test decides when the next poll happens.
func drive(t *testing.T, m tea.Model, cmd tea.Cmd) (tea.Model, int) {
	t.Helper()
	ticks := 0
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case tickMsg:
			ticks++
		default:
			var next tea.Cmd
			m, next = m.Update(msg)
			queue = append(queue, next)
		}
	}
	return m, ticks
}

func key(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func TestAppQuitsOnQ(t *testing.T) {
	m := start(t, New(samOptions(&fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}})))
	_, cmd := m.Update(key('q'))
	require.NotNil(t, cmd)
	require.IsType(t, tea.QuitMsg{}, cmd())
}

func TestAppShowsAccountHeader(t *testing.T) {
	m := New(samOptions(&fakeMailbox{me: api.Me{Name: "sam", Team: "acme"}}))
	require.Contains(t, m.View().Content, "tamx · work", "the account name stands in until /me answers")

	v := start(t, m).View()
	require.Contains(t, v.Content, "tamx · sam@acme")
	require.True(t, v.AltScreen)
}

func TestAppHeaderSanitizesServerName(t *testing.T) {
	m := start(t, New(samOptions(&fakeMailbox{me: api.Me{Name: "sam\x1b[2J", Team: "acme\r"}})))
	content := m.View().Content
	require.NotContains(t, content, "\x1b[2J")
	require.NotContains(t, content, "\r")
}

func TestAppShowsMeError(t *testing.T) {
	m := start(t, New(samOptions(&fakeMailbox{meErr: errors.New("connection refused")})))
	content := m.View().Content
	require.Contains(t, content, "tamx · work")
	require.Contains(t, content, "connection refused")
}

func TestAppCallsEndWithOptionsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o := samOptions(&fakeMailbox{hang: true})
	o.Context = ctx

	done := make(chan tea.Model, 1)
	go func() { done <- start(t, New(o)) }()
	select {
	case m := <-done:
		require.Contains(t, m.View().Content, "context canceled")
	case <-time.After(5 * time.Second):
		t.Fatal("the /me call did not end with the cancelled Options.Context")
	}
}
