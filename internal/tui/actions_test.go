package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

var backspaceKey = tea.KeyPressMsg{Code: tea.KeyBackspace}

// typeText sends each rune of s as a key.
func typeText(t *testing.T, m tea.Model, s string) tea.Model {
	t.Helper()
	for _, r := range s {
		m, _ = send(t, m, key(r))
	}
	return m
}

func TestDeleteOwnCopy(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	mail.listCalls()

	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))

	deletes, _, _ := mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{4}}}, deletes)
	require.NotEmpty(t, mail.listCalls(), "the view reloads after the action")
	_ = m
}

func TestDeleteAppliesToCursorLetter(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, downKey)
	m, _ = send(t, m, key('d'))
	_, _ = send(t, m, key('y'))

	deletes, _, _ := mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{3}}}, deletes)
}

func TestDeleteOfOpenLetterClosesIt(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	require.NotNil(t, m.(app).open)

	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))

	deletes, _, _ := mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{4}}}, deletes)
	require.Nil(t, m.(app).open)
}

func TestDeleteOwnCopyNeedsConfirm(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('d'))
	require.Contains(t, m.View().Content, "Delete this letter? y/N")
	for _, k := range []tea.KeyPressMsg{key('x'), key('d'), key('q'), downKey} {
		m, _ = send(t, m, k)
	}
	require.Contains(t, m.View().Content, "Delete this letter? y/N", "other keys leave the question open")
	require.Equal(t, 0, m.(app).cursor, "the cursor does not move under a prompt")
	for _, back := range []tea.KeyPressMsg{key('n'), key('N'), enterKey, escKey} {
		m, _ = send(t, m, back)
		require.Nil(t, m.(app).prompt)
		m, _ = send(t, m, key('d'))
	}
	deletes, _, _ := mail.actionCalls()
	require.Empty(t, deletes, "nothing deleted without y")

	m, _ = send(t, m, key('Y'))
	deletes, _, _ = mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{4}}}, deletes)
	require.NotContains(t, m.View().Content, "Delete this letter?")
}

// A poll that reloads the list while the question is open does not change the letter it is about.
func TestDeleteOwnCopyKeepsLetterAcrossPoll(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('d'))
	mail.set(func(f *fakeMailbox) {
		f.lists = inboxOf(
			api.Header{ID: 9, From: "pete", To: []string{"sam"}, Subject: "fresh", CreatedAt: testDay},
			api.Header{ID: 4, ThreadID: 3, From: "jack", To: []string{"sam"}, Subject: "Re: db schema", CreatedAt: testDay},
		)
	})
	m, _ = send(t, m, tickMsg{})
	require.Equal(t, int64(9), m.(app).list.Messages[m.(app).cursor].ID, "the new letter is under the cursor now")
	require.Contains(t, m.View().Content, "Delete this letter? y/N")

	_, _ = send(t, m, key('y'))

	deletes, _, _ := mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{4}}}, deletes)
}

func TestDeleteEveryoneNeedsConfirm(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('D'))
	require.Contains(t, m.View().Content, "Delete for everyone? y/N")
	m, _ = send(t, m, key('n'))
	deletes, _, _ := mail.actionCalls()
	require.Empty(t, deletes)
	require.NotContains(t, m.View().Content, "Delete for everyone?")

	m, _ = send(t, m, key('D'))
	m, _ = send(t, m, key('y'))
	deletes, _, _ = mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{4}, Everyone: true}}, deletes)
	require.NotContains(t, m.View().Content, "Delete for everyone?")
}

func TestDeleteEveryoneIgnoresOtherKeys(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('D'))
	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('q'))
	m, _ = send(t, m, downKey)

	deletes, _, _ := mail.actionCalls()
	require.Empty(t, deletes)
	require.Contains(t, m.View().Content, "Delete for everyone? y/N")
	require.Equal(t, 0, m.(app).cursor, "the cursor does not move under a prompt")
}

func TestEscCancelsPrompt(t *testing.T) {
	for _, k := range []rune{'d', 'D', 'm', 'M'} {
		mail := twoLetters()
		m := start(t, New(samOptions(mail)))

		m, _ = send(t, m, key(k))
		require.NotNil(t, m.(app).prompt, "key %c", k)
		m, _ = send(t, m, escKey)

		require.Nil(t, m.(app).prompt, "key %c", k)
		deletes, moves, added := mail.actionCalls()
		require.Empty(t, deletes)
		require.Empty(t, moves)
		require.Empty(t, added)
	}
}

func TestMoveAsksFolderAndMoves(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	mail.listCalls()

	m, _ = send(t, m, key('m'))
	require.Contains(t, m.View().Content, "Move to folder:")
	m = typeText(t, m, "Archivx")
	m, _ = send(t, m, backspaceKey)
	m = typeText(t, m, "e")
	require.Contains(t, m.View().Content, "Move to folder: Archive")
	m, _ = send(t, m, enterKey)

	_, moves, _ := mail.actionCalls()
	require.Equal(t, []movedTo{{ids: []int64{4}, folder: "Archive"}}, moves)
	require.Nil(t, m.(app).prompt)
	require.NotEmpty(t, mail.listCalls())
}

func TestMoveRejectsBadFolder(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('m'))
	m = typeText(t, m, "../x")
	m, _ = send(t, m, enterKey)

	_, moves, _ := mail.actionCalls()
	require.Empty(t, moves)
	require.NotNil(t, m.(app).prompt, "the prompt stays open")
	content := m.View().Content
	require.Contains(t, content, "Move to folder: ../x")
	require.Contains(t, content, "bad_folder")
}

func TestMoveRejectsSent(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('m'))
	m = typeText(t, m, "Sent")
	m, _ = send(t, m, enterKey)

	_, moves, _ := mail.actionCalls()
	require.Empty(t, moves)
	require.Contains(t, m.View().Content, "reserved_folder")
}

func TestMoveInFeedIsAllowed(t *testing.T) {
	mail := twoLetters()
	mail.lists["*"] = mail.lists["Inbox"]
	m := feedModel(t, mail)
	require.Equal(t, feedView, m.(app).folder)
	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})

	m, _ = send(t, m, key('m'))
	m = typeText(t, m, "Work")
	_, _ = send(t, m, enterKey)

	_, moves, _ := mail.actionCalls()
	require.Equal(t, []movedTo{{ids: []int64{4}, folder: "Work"}}, moves)
}

func TestMuteThreadAddsRule(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('M'))
	content := m.View().Content
	require.Contains(t, content, "sender")
	require.Contains(t, content, "group")
	require.Contains(t, content, "thread")
	m, _ = send(t, m, key('t'))

	_, _, added := mail.actionCalls()
	require.Equal(t, []api.Rule{{ThreadID: 3, Folder: "Muted", MarkRead: true}}, added)
	require.Nil(t, m.(app).prompt)
}

func TestMuteSenderAndGroup(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('M'))
	m, _ = send(t, m, key('s'))
	m, _ = send(t, m, key('M'))
	_, _ = send(t, m, key('g'))

	_, _, added := mail.actionCalls()
	require.Equal(t, []api.Rule{
		{From: "jack", Folder: "Muted", MarkRead: true},
		{To: "dev", Folder: "Muted", MarkRead: true},
	}, added)
}

func TestMuteWithoutGroupDoesNotOfferGroup(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, downKey) // letter 3 has no groups

	m, _ = send(t, m, key('M'))
	require.NotContains(t, m.View().Content, "group")
	m, _ = send(t, m, key('g'))

	_, _, added := mail.actionCalls()
	require.Empty(t, added)
	require.NotNil(t, m.(app).prompt, "a choice not offered does nothing")
}

func TestMuteUsesOpenLetter(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, downKey) // scrolls the letter, the list cursor stays

	m, _ = send(t, m, key('M'))
	_, _ = send(t, m, key('g'))

	_, _, added := mail.actionCalls()
	require.Equal(t, []api.Rule{{To: "dev", Folder: "Muted", MarkRead: true}}, added)
}

func TestRefusalShownInStatus(t *testing.T) {
	mail := twoLetters()
	mail.actErr = &client.APIError{Status: 403, Code: "forbidden", Message: "not your letter\x1b[2J"}
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))

	content := m.View().Content
	require.Contains(t, content, "forbidden: not your letter")
	require.NotContains(t, content, "\x1b[2J")
	require.NotNil(t, m.(app).list.Messages, "the list stays")
}

func TestActionsIgnoredInFolderPane(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('m'))

	deletes, _, _ := mail.actionCalls()
	require.Empty(t, deletes)
	require.Nil(t, m.(app).prompt)
}

func TestRefusalClearsOnNextKey(t *testing.T) {
	mail := twoLetters()
	mail.actErr = &client.APIError{Status: 403, Code: "forbidden", Message: "not your letter"}
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))
	require.Contains(t, m.View().Content, "forbidden: not your letter")

	m, _ = send(t, m, key('j'))

	require.NotContains(t, m.View().Content, "forbidden: not your letter")
}
