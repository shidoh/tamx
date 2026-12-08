package tui

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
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
	return Options{Accounts: []Account{{Name: "work", Team: "acme", Mail: mail}}, Poll: time.Millisecond, Now: clock.Now, StartFolder: inboxFolder}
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
// test decides when the next poll happens; a watchStartMsg is not delivered either.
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
		case watchStartMsg:
			// like a tick, the test decides when a watch waits: send(t, m, msg)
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

func TestMeRecoversOnTick(t *testing.T) {
	mail := &fakeMailbox{meErr: errors.New("connection refused")}
	m := start(t, New(adminOptions(mail, twoUsers())))
	content := m.View().Content
	require.Contains(t, content, "tamx · work")
	require.Contains(t, content, "offline, retrying: connection refused")
	require.NotContains(t, content, adminTab)

	mail.set(func(f *fakeMailbox) { f.meErr = nil })
	m, _ = send(t, m, tickMsg{})

	content = m.View().Content
	require.Contains(t, content, "tamx · sam@acme")
	require.Contains(t, content, adminTab)
	require.NotContains(t, content, "connection refused")
}

func TestMeUnauthorizedShowsLoginHint(t *testing.T) {
	mail := &fakeMailbox{meErr: &client.APIError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "bad token"}}
	m := start(t, New(samOptions(mail)))

	require.Contains(t, m.View().Content, "unauthorized: run tamx login")
}

func TestMeRetryWaitsForTheRequestUnderWay(t *testing.T) {
	mail := &fakeMailbox{meErr: errors.New("connection refused")}
	m := start(t, New(samOptions(mail)))
	m, first := m.Update(tickMsg{})
	_, second := m.Update(tickMsg{})

	_ = messagesOf(first)
	before, _ := mail.counted()
	_ = messagesOf(second)
	after, _ := mail.counted()
	require.Equal(t, before, after, "no second /me while one is under way")
}

func TestMeSuccessClearsLostAdminStatus(t *testing.T) {
	adm := twoUsers()
	adm.err = &client.APIError{Status: http.StatusForbidden, Code: "forbidden"}
	m := start(t, New(adminOptions(&fakeMailbox{}, adm)))
	m, _ = send(t, m, key('2'))
	require.Contains(t, m.View().Content, notAdminStatus)

	m, _ = send(t, m, meMsg{gen: m.(app).gen, me: api.Me{Name: "sam", Team: "acme"}})

	require.NotContains(t, m.View().Content, notAdminStatus)
}

func TestFailedRulesRetryWithOtherCounts(t *testing.T) {
	mail := &fakeMailbox{rulesErr: errors.New("connection refused"),
		rules: api.RuleList{Rules: []api.Rule{{From: "jack", Folder: "ci"}}}}
	clock := &fakeClock{now: testDay}
	o := samOptions(mail)
	o.Now = clock.Now
	m := start(t, New(o))
	require.NotContains(t, m.View().Content, "ci")

	mail.set(func(f *fakeMailbox) { f.rulesErr = nil })
	m, _ = send(t, m, tickMsg{})
	_, rules := mail.counted()
	require.Equal(t, 1, rules, "Inbox-only ticks do not reload the rules")

	clock.advance(otherCountsEvery)
	m, _ = send(t, m, tickMsg{})

	_, rules = mail.counted()
	require.Equal(t, 2, rules)
	require.Contains(t, m.View().Content, "ci")
	require.Contains(t, mail.listCalls(), client.ListOptions{Folder: "ci", Unread: true, Limit: 1})
}
