package tui

import (
	"errors"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

func TestTickLoadsCurrentViewAndInboxCount(t *testing.T) {
	mail := &fakeMailbox{rules: api.RuleList{Rules: []api.Rule{{From: "jack", Folder: "ci"}}}}
	clock := &fakeClock{now: testDay}
	o := samOptions(mail)
	o.Now = clock.Now
	m := start(t, New(o))
	mail.listCalls()

	m, ticks := send(t, m, tickMsg{})
	require.Equal(t, 1, ticks, "the next tick is scheduled")
	require.ElementsMatch(t, []client.ListOptions{
		{Folder: "Inbox", Limit: 50},
		{Folder: "Inbox", Unread: true, Limit: 1},
	}, mail.listCalls())

	clock.advance(otherCountsEvery)
	_, ticks = send(t, m, tickMsg{})
	require.Equal(t, 1, ticks)
	require.ElementsMatch(t, []client.ListOptions{
		{Folder: "Inbox", Limit: 50},
		{Folder: "Inbox", Unread: true, Limit: 1},
		{Folder: "Archive", Unread: true, Limit: 1},
		{Folder: "Muted", Unread: true, Limit: 1},
		{Folder: "ci", Unread: true, Limit: 1},
	}, mail.listCalls())
}

func TestOtherCountsWaitAMinuteAfterTheLastRefresh(t *testing.T) {
	mail := &fakeMailbox{}
	clock := &fakeClock{now: testDay}
	o := samOptions(mail)
	o.Now = clock.Now
	m := start(t, New(o))

	clock.advance(otherCountsEvery)
	m, _ = send(t, m, tickMsg{})
	mail.listCalls()

	clock.advance(otherCountsEvery - time.Second)
	_, _ = send(t, m, tickMsg{})
	require.Len(t, mail.listCalls(), 2, "view and Inbox count only")
}

func TestNewLettersAreMarked(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 5, From: "jack", Subject: "old news"})}
	m := start(t, New(samOptions(mail)))
	require.False(t, isBold(lineWith(t, m.View().Content, "old news")), "the first load has nothing new")

	mail.set(func(f *fakeMailbox) {
		f.lists = inboxOf(api.Header{ID: 7, From: "pete", Subject: "fresh"}, api.Header{ID: 5, From: "jack", Subject: "old news"})
	})
	m, _ = send(t, m, tickMsg{})

	content := m.View().Content
	require.True(t, isBold(lineWith(t, content, "fresh")))
	require.False(t, isBold(lineWith(t, content, "old news")))

	m, _ = send(t, m, tickMsg{})
	require.True(t, isBold(lineWith(t, m.View().Content, "fresh")), "new until opened or the folder is left")
}

func TestPollErrorKeepsListAndShowsStatus(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 5, From: "jack", Subject: "PR review"})}
	m := start(t, New(samOptions(mail)))

	mail.set(func(f *fakeMailbox) { f.listErr = errors.New("dial tcp: connection refused") })
	m, ticks := send(t, m, tickMsg{})

	require.Equal(t, 1, ticks, "polling continues")
	content := m.View().Content
	require.Contains(t, content, "PR review")
	require.Contains(t, content, "offline, retrying")

	mail.set(func(f *fakeMailbox) { f.listErr = nil })
	m, _ = send(t, m, tickMsg{})
	require.NotContains(t, m.View().Content, "offline, retrying", "the next good load clears the status")
}

func TestUnauthorizedShowsLoginHint(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 5, From: "jack", Subject: "PR review"})}
	m := start(t, New(samOptions(mail)))

	mail.set(func(f *fakeMailbox) {
		f.listErr = fmt.Errorf("list: %w", &client.APIError{Status: 401, Code: "unauthorized", Message: "bad token"})
	})
	m, ticks := send(t, m, tickMsg{})

	require.Equal(t, 1, ticks)
	content := m.View().Content
	require.Contains(t, content, "unauthorized: run tamx login")
	require.Contains(t, content, "PR review")
}

func TestServerRefusalShowsItsText(t *testing.T) {
	mail := &fakeMailbox{}
	m := start(t, New(samOptions(mail)))

	mail.set(func(f *fakeMailbox) {
		f.listErr = &client.APIError{Status: 400, Code: "bad_request", Message: "bad folder\x1b[2J"}
	})
	m, _ = send(t, m, tickMsg{})

	content := m.View().Content
	require.Contains(t, content, "bad_request: bad folder")
	require.NotContains(t, content, "\x1b[2J")
}

func TestStaleLoadIsDropped(t *testing.T) {
	mail := &fakeMailbox{
		lists: map[string]api.MessageList{
			"Inbox":   {Messages: []api.Header{{ID: 5, Subject: "inbox letter"}}},
			"Archive": {Messages: []api.Header{{ID: 4, Subject: "archive letter"}}},
		},
	}
	m := start(t, New(samOptions(mail)))
	m, inboxLoad := m.Update(tickMsg{}) // an Inbox load goes out and has not answered yet
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	m, archiveLoad := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	for _, msg := range messagesOf(inboxLoad) {
		if _, ok := msg.(listLoadedMsg); ok {
			m, _ = m.Update(msg) // the Inbox answer comes after Archive was entered
		}
	}
	require.NotContains(t, m.View().Content, "inbox letter")
	mail.listCalls()

	m, _ = send(t, m, tickMsg{})
	for _, c := range mail.listCalls() {
		require.True(t, c.Unread, "no second load while the Archive load is under way: %+v", c)
	}

	m, _ = drive(t, m, archiveLoad)
	require.Contains(t, m.View().Content, "archive letter")
	_, _ = send(t, m, tickMsg{})
	require.Contains(t, mail.listCalls(), client.ListOptions{Folder: "Archive", Limit: listLimit})
}

// messagesOf runs cmd and the batches in it once and returns their messages but ticks.
func messagesOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, messagesOf(c)...)
		}
		return out
	case tickMsg, nil:
		return nil
	default:
		return []tea.Msg{msg}
	}
}
