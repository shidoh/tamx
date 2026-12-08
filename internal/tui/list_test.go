package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func inboxOf(h ...api.Header) map[string]api.MessageList {
	return map[string]api.MessageList{"Inbox": {Messages: h}}
}

func TestListSanitizesHostileSubject(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 3, From: "jack\x1b[31m", Subject: "\x1b[2Jboom\r", To: []string{"sam‮"}})}
	content := start(t, New(samOptions(mail))).View().Content

	require.Contains(t, content, "boom")
	require.NotContains(t, content, "\x1b[2J")
	require.NotContains(t, content, "\x1b[31m")
	require.NotContains(t, content, "\r")
	require.NotContains(t, content, "‮")
}

func TestNarrowTerminalRendersListOnly(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 3, From: "jack", To: []string{"sam"}, Subject: "PR #12 review of the database schema change"})}
	m, _ := send(t, start(t, New(samOptions(mail))), tea.WindowSizeMsg{Width: 40, Height: 12})

	content := m.View().Content
	require.NotContains(t, content, "Archive", "no folder pane")
	require.Contains(t, content, "jack")
	require.Contains(t, content, "PR #12", "the columns shrink so the subject still shows")
	lines := strings.Split(content, "\n")
	require.LessOrEqual(t, len(lines), 12)
	for _, l := range lines {
		require.LessOrEqual(t, ansi.StringWidth(l), 40, "line %q", l)
	}
}

func TestTinyTerminalDoesNotPanic(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 3, From: "jack", Subject: "hi"})}
	m := start(t, New(samOptions(mail)))
	for _, size := range []tea.WindowSizeMsg{{Width: 1, Height: 1}, {Width: 0, Height: 0}, {Width: 10, Height: 3}} {
		m, _ = send(t, m, size)
		require.NotPanics(t, func() { m.View() })
	}
}

func TestRecipientsFallBackToGroups(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(
		api.Header{ID: 4, From: "alex", Groups: []string{"dev"}, Subject: "Deploy done"},
		api.Header{ID: 3, From: "jack", To: []string{"sam", "pete"}, Groups: []string{"dev"}, Subject: "PR review"},
	)}
	content := start(t, New(samOptions(mail))).View().Content

	require.Contains(t, lineWith(t, content, "Deploy done"), "→ dev")
	require.Contains(t, lineWith(t, content, "PR review"), "→ sam, pete")
}

func TestUnreadLettersAreMarked(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(
		api.Header{ID: 4, From: "alex", Subject: "unread one"},
		api.Header{ID: 3, From: "jack", Subject: "seen already", Read: true},
	)}
	content := start(t, New(samOptions(mail))).View().Content

	require.Contains(t, lineWith(t, content, "unread one"), unreadMark)
	require.NotContains(t, lineWith(t, content, "seen already"), unreadMark)
}

func TestCursorRowAlignsWithOtherRows(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(
		api.Header{ID: 4, From: "alex", To: []string{"sam"}, Subject: "first"},
		api.Header{ID: 3, From: "jack", To: []string{"sam"}, Subject: "second"},
	)}
	m, _ := send(t, start(t, New(samOptions(mail))), tea.WindowSizeMsg{Width: 40, Height: 12})

	content := m.View().Content
	arrowAt := func(line string) int { return ansi.StringWidth(line[:strings.Index(line, "→")]) }
	require.Equal(t, arrowAt(lineWith(t, content, "second")), arrowAt(lineWith(t, content, "first")))
}
