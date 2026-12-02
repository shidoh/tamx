package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

func TestFolderNamesFromRulesAndLetters(t *testing.T) {
	rules := api.RuleList{Rules: []api.Rule{
		{From: "jack", Folder: "ci"},
		{From: "pete", Ignore: true},
		{Kind: "notice", Folder: "Inbox"},
	}}
	seen := []api.Header{{Folder: "deploy/prod"}, {Folder: "ci"}, {Folder: "Inbox"}, {Folder: ""}}

	require.Equal(t, []string{"Inbox", "Archive", "Muted", "Sent", "ci", "deploy/prod", "Feed"}, folderNames(rules, seen))
}

func TestFolderPaneShowsUnreadCounts(t *testing.T) {
	mail := &fakeMailbox{
		rules:  api.RuleList{Rules: []api.Rule{{From: "jack", Folder: "ci"}}},
		unread: map[string]int{"Inbox": 3, "ci": 12},
	}
	m, _ := send(t, start(t, New(samOptions(mail))), tea.WindowSizeMsg{Width: 100, Height: 20})

	content := m.View().Content
	require.Regexp(t, `Inbox +3 `, content)
	require.Regexp(t, `ci +12 `, content)
	require.Contains(t, content, "Archive")
	require.Contains(t, content, "Feed")
}

func TestEnteringFolderLoadsItAndCountsEveryFolder(t *testing.T) {
	mail := &fakeMailbox{
		rules: api.RuleList{Rules: []api.Rule{{From: "jack", Folder: "ci"}}},
		lists: map[string]api.MessageList{"Archive": {Messages: []api.Header{{ID: 4, From: "pete", Subject: "old plan"}}}},
	}
	m := start(t, New(samOptions(mail)))
	mail.listCalls()

	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	m, ticks := send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	require.Zero(t, ticks, "entering a folder does not start a second poll")
	require.ElementsMatch(t, []client.ListOptions{
		{Folder: "Archive", Limit: listLimit},
		{Folder: "Inbox", Unread: true, Limit: 1},
		{Folder: "Archive", Unread: true, Limit: 1},
		{Folder: "Muted", Unread: true, Limit: 1},
		{Folder: "ci", Unread: true, Limit: 1},
	}, mail.listCalls())
	require.Contains(t, m.View().Content, "old plan")
}

func TestLeavingFolderForgetsNewMarks(t *testing.T) {
	mail := &fakeMailbox{lists: map[string]api.MessageList{"Inbox": {Messages: []api.Header{{ID: 5, Subject: "old news"}}}}}
	m := start(t, New(samOptions(mail)))
	mail.set(func(f *fakeMailbox) {
		f.lists = map[string]api.MessageList{"Inbox": {Messages: []api.Header{{ID: 7, Subject: "fresh"}, {ID: 5, Subject: "old news"}}}}
	})
	m, _ = send(t, m, tickMsg{})
	require.True(t, isBold(lineWith(t, m.View().Content, "fresh")))

	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter}) // Archive
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter}) // back to Inbox

	require.False(t, isBold(lineWith(t, m.View().Content, "fresh")))
}

// lineWith returns the one line of content that contains s.
func lineWith(t *testing.T, content, s string) string {
	t.Helper()
	var found []string
	for _, l := range strings.Split(content, "\n") {
		if strings.Contains(l, s) {
			found = append(found, l)
		}
	}
	require.Len(t, found, 1, "lines with %q in:\n%s", s, content)
	return found[0]
}

func isBold(line string) bool { return strings.Contains(line, "\x1b[1m") }
