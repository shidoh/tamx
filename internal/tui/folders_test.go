package tui

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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

	require.Equal(t, []string{threadsView, "Inbox", "Archive", "Muted", "Sent", "ci", "deploy/prod", feedView}, folderNames(rules, seen))
}

func TestRealFolderNamedFeedIsNotHiddenByTheFeed(t *testing.T) {
	rules := api.RuleList{Rules: []api.Rule{{From: "jack", Folder: "Feed"}}}
	require.Equal(t, []string{threadsView, "Inbox", "Archive", "Muted", "Sent", "Feed", feedView}, folderNames(rules, nil))
	require.Contains(t, countedFolders(folderNames(rules, nil)), "Feed", "a real Feed folder has a counter")

	mail := &fakeMailbox{rules: rules, unread: map[string]int{"Feed": 2}}
	content := start(t, New(samOptions(mail))).View().Content
	require.Regexp(t, `Feed +2 `, content)
	require.Equal(t, 2, strings.Count(content, "Feed"), "the real folder and the virtual Feed")
}

func TestFolderCursorStaysOnItsFolderWhenFoldersChange(t *testing.T) {
	mail := &fakeMailbox{rules: api.RuleList{Rules: []api.Rule{{From: "jack", Folder: "zeta"}}}}
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	for range 4 {
		m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	} // Inbox Archive Muted Sent [zeta] Feed

	mail.set(func(f *fakeMailbox) { f.lists = inboxOf(api.Header{ID: 9, Folder: "alpha", Subject: "filed"}) })
	m, _ = send(t, m, tickMsg{}) // alpha now sorts in before zeta
	mail.listCalls()
	_, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	require.Contains(t, mail.listCalls(), client.ListOptions{Folder: "zeta", Limit: listLimit})
}

func TestHugeCounterKeepsTheFolderPaneWidth(t *testing.T) {
	mail := &fakeMailbox{unread: map[string]int{"Inbox": 123456}}
	m, _ := send(t, start(t, New(samOptions(mail))), tea.WindowSizeMsg{Width: 100, Height: 12})

	lines := strings.Split(m.View().Content, "\n")
	for _, l := range lines[1 : len(lines)-2] { // the panes, without header, status and hints
		cells := []rune(ansi.Strip(l))
		require.Contains(t, "│┐┘", string(cells[folderPaneWidth+1]), "folder pane border in %q", l)
	}
}

func TestCountsGoOnPastAFailingFolder(t *testing.T) {
	mail := &fakeMailbox{
		rules:    api.RuleList{Rules: []api.Rule{{From: "jack", Folder: "ci"}}},
		unread:   map[string]int{"Muted": 4, "ci": 5},
		countErr: map[string]error{"Archive": &client.APIError{Status: 503, Code: "unavailable", Message: "busy"}},
	}
	m := start(t, New(samOptions(mail)))

	content := m.View().Content
	require.Regexp(t, `Muted +4 `, content)
	require.Regexp(t, `ci +5 `, content)
	require.Contains(t, content, "unavailable: busy")
}

func TestSuccessfulCountsClearTheStatus(t *testing.T) {
	mail := &fakeMailbox{countErr: map[string]error{"Inbox": errors.New("connection refused")}}
	m := start(t, New(samOptions(mail)))
	require.Contains(t, m.View().Content, "offline, retrying")

	m, _ = send(t, m, countsMsg{counts: map[string]int{"Inbox": 2}})
	content := m.View().Content
	require.NotContains(t, content, "offline, retrying")
	require.Regexp(t, `Inbox +2 `, content)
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

// isBold reports whether line turns bold on, alone ("\x1b[1m") or with other attributes ("\x1b[1;7m").
func isBold(line string) bool { return boldSGR.MatchString(line) }

var boldSGR = regexp.MustCompile(`\x1b\[(?:\d+;)*1(?:;\d+)*m`)
