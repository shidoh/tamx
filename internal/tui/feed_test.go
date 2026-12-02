package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

func ids(l api.MessageList) []int64 {
	var out []int64
	for _, h := range l.Messages {
		out = append(out, h.ID)
	}
	return out
}

func TestFeedUsesOneRequestOnNewServer(t *testing.T) {
	mail := &fakeMailbox{lists: map[string]api.MessageList{
		model.FolderAll: {Messages: []api.Header{{ID: 5, Folder: "Inbox"}, {ID: 3, Folder: "Sent"}}},
	}}

	list, err := loadFeed(context.Background(), mail, []string{"Inbox", "Archive"}, 50)

	require.NoError(t, err)
	require.Equal(t, []int64{5, 3}, ids(list))
	require.Equal(t, []client.ListOptions{{Folder: "*", All: true, Limit: 50}}, mail.listCalls())
}

func TestFeedFallbackMergesFoldersAndSent(t *testing.T) {
	mail := &fakeMailbox{oldServer: true, lists: map[string]api.MessageList{
		"Inbox":   {Messages: []api.Header{{ID: 5, Folder: "Inbox"}, {ID: 2, Folder: "Inbox"}}},
		"Archive": {Messages: []api.Header{{ID: 4, Folder: "Archive"}}},
		"Sent":    {Messages: []api.Header{{ID: 5, Folder: "Sent"}, {ID: 3, Folder: "Sent"}}},
	}}

	list, err := loadFeed(context.Background(), mail, []string{"Inbox", "Archive"}, 50)

	require.NoError(t, err)
	require.Equal(t, []int64{5, 4, 3, 2}, ids(list))
	require.Equal(t, "Inbox", list.Messages[0].Folder, "the non-Sent copy wins")
	require.ElementsMatch(t, []client.ListOptions{
		{Folder: "Inbox", All: true, Limit: 50},
		{Folder: "Archive", All: true, Limit: 50},
		{Folder: "Sent", Limit: 50},
	}, mail.listCalls())
}

func TestFeedFallbackCutsToLimit(t *testing.T) {
	mail := &fakeMailbox{oldServer: true, lists: map[string]api.MessageList{
		"Inbox": {Messages: []api.Header{{ID: 5}, {ID: 2}}},
		"Sent":  {Messages: []api.Header{{ID: 3}}},
	}}
	list, err := loadFeed(context.Background(), mail, []string{"Inbox"}, 2)
	require.NoError(t, err)
	require.Equal(t, []int64{5, 3}, ids(list))
}

func TestFeedFallbackFailsWhenAFolderFails(t *testing.T) {
	mail := &fakeMailbox{oldServer: true, listErr: errors.New("boom")}
	_, err := loadFeed(context.Background(), mail, []string{"Inbox"}, 50)
	require.ErrorContains(t, err, "boom")
}

func feedModel(t *testing.T, mail *fakeMailbox) tea.Model {
	t.Helper()
	m := start(t, New(samOptions(mail)))
	return openFolder(t, m, feedView)
}

// openFolder moves the folder cursor to folder f and opens it.
func openFolder(t *testing.T, m tea.Model, f string) tea.Model {
	t.Helper()
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	folders := m.(app).folders()
	at := m.(app).folderCursor(folders)
	want := slices.Index(folders, f)
	require.GreaterOrEqual(t, want, 0, "folder %q is known", f)
	for ; at < want; at++ {
		m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	return m
}

func TestEnteringFeedNeverSendsFeedKeyToServer(t *testing.T) {
	for _, old := range []bool{false, true} {
		mail := &fakeMailbox{oldServer: old, lists: map[string]api.MessageList{
			"*":     {Messages: []api.Header{{ID: 5, Folder: "Inbox", From: "jack", Subject: "feed letter"}}},
			"Inbox": {Messages: []api.Header{{ID: 5, Folder: "Inbox", From: "jack", Subject: "feed letter"}}},
		}}
		m := start(t, New(samOptions(mail)))
		mail.listCalls()
		m = openFolder(t, m, feedView)

		for _, c := range mail.listCalls() {
			require.NotEqual(t, feedView, c.Folder)
		}
		require.Contains(t, m.View().Content, "feed letter", "old=%v", old)
	}
}

func TestFeedChecksSupportOnEveryLoad(t *testing.T) {
	mail := &fakeMailbox{oldServer: true}
	m := feedModel(t, mail)
	first := mail.feedChecks
	require.Positive(t, first)

	mail.set(func(f *fakeMailbox) { f.oldServer = false })
	mail.listCalls()
	_, _ = send(t, m, tickMsg{})
	require.Greater(t, mail.feedChecks, first, "a false answer is never cached")
	require.Contains(t, mail.listCalls(), client.ListOptions{Folder: "*", All: true, Limit: listLimit})
}

func TestFeedRowShowsFolder(t *testing.T) {
	mail := &fakeMailbox{lists: map[string]api.MessageList{
		"*": {Messages: []api.Header{{ID: 5, Folder: "Archive", From: "jack", Subject: "old thread"}}},
	}}
	m := feedModel(t, mail)
	require.Contains(t, lineWith(t, m.View().Content, "old thread"), "Archive")
}

func TestInboxRowHasNoFolderColumn(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 5, Folder: "Inbox", From: "jack", Subject: "plain"})}
	m, _ := send(t, start(t, New(samOptions(mail))), tea.WindowSizeMsg{Width: 50, Height: 12})
	line := lineWith(t, m.View().Content, "plain")
	require.NotContains(t, line, "Inbox")
}

func TestSucceedingCountKeepsListFailure(t *testing.T) {
	mail := &fakeMailbox{lists: inboxOf(api.Header{ID: 5, From: "jack", Subject: "PR review"})}
	m := start(t, New(samOptions(mail)))

	mail.set(func(f *fakeMailbox) { f.listErr = errors.New("dial tcp: connection refused") })
	m, _ = send(t, m, tickMsg{})
	require.Contains(t, m.View().Content, "offline, retrying")

	m, _ = send(t, m, countsMsg{counts: map[string]int{"Inbox": 2}})
	require.Contains(t, m.View().Content, "offline, retrying", "a good count does not wipe the list failure")
}

func TestFeedRowSanitizesHostileFolder(t *testing.T) {
	mail := &fakeMailbox{lists: map[string]api.MessageList{
		"*": {Messages: []api.Header{{ID: 5, Folder: "ci\x1b[2J\rx", From: "jack", Subject: "hostile folder"}}},
	}}
	content := feedModel(t, mail).View().Content
	require.Contains(t, content, "jack")
	require.NotContains(t, content, "\x1b[2J")
	require.NotContains(t, content, "\r")
}

func TestSameFailureInListAndCountShowsOnce(t *testing.T) {
	mail := &fakeMailbox{
		listErr:  errors.New("dial tcp: connection refused"),
		countErr: map[string]error{},
	}
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, countsMsg{err: errors.New("dial tcp: connection refused")})
	a := m.(app)
	require.NotEmpty(t, a.listConn)
	require.Equal(t, a.listConn, a.countConn)
	require.Equal(t, 1, strings.Count(a.statusLine(), "offline, retrying"))
}
