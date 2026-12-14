package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestCloseAsksNoteAndClosesThread(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	mail.listCalls()

	m, _ = send(t, m, key('x'))
	require.Contains(t, m.View().Content, "Close the thread, note (optional):")
	m = typeText(t, m, "shipped")
	m, _ = send(t, m, enterKey)

	require.Equal(t, []threadCall{{id: 4, note: "shipped"}}, mail.closeCalls())
	require.Nil(t, m.(app).prompt)
	require.NotEmpty(t, mail.listCalls(), "the view reloads after the action")
}

func TestCloseWithoutNote(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('x'))
	_, _ = send(t, m, enterKey)

	require.Equal(t, []threadCall{{id: 4}}, mail.closeCalls())
}

func TestCloseNoteIsCapped(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('x'))
	m = typeText(t, m, strings.Repeat("a", maxCloseNoteRunes+10))
	_, _ = send(t, m, enterKey)

	require.Equal(t, []threadCall{{id: 4, note: strings.Repeat("a", maxCloseNoteRunes)}}, mail.closeCalls())
}

func TestCloseCancelledByEsc(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('x'))
	m = typeText(t, m, "no")
	m, _ = send(t, m, escKey)

	require.Nil(t, m.(app).prompt)
	require.Empty(t, mail.closeCalls())
}

func TestReopenClosedThreadNeedsConfirm(t *testing.T) {
	mail := twoLetters()
	mail.lists["Inbox"].Messages[0].Closed = true
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('x'))
	require.Contains(t, m.View().Content, "Reopen the thread? y/N")
	m, _ = send(t, m, key('n'))
	require.Empty(t, mail.reopenCalls())

	m, _ = send(t, m, key('x'))
	_, _ = send(t, m, key('y'))

	require.Equal(t, []int64{4}, mail.reopenCalls())
	require.Empty(t, mail.closeCalls())
}

func TestCloseOpenLetterShowsItsNewState(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	require.NotNil(t, m.(app).open)
	gets, _ := mail.readCalls()
	mail.set(func(f *fakeMailbox) {
		l := f.letters[4]
		l.Closed = &api.Closure{By: "sam", Note: "shipped", At: testDay}
		f.letters[4] = l
	})

	m, _ = send(t, m, key('x'))
	m = typeText(t, m, "shipped")
	m, _ = send(t, m, enterKey)

	after, _ := mail.readCalls()
	require.Greater(t, len(after), len(gets), "the open letter is fetched again")
	require.Contains(t, m.View().Content, "Closed: by sam")
}

func TestCloseInThreadsViewClosesThreadUnderCursor(t *testing.T) {
	mail := twoThreads()
	m := start(t, New(threadsOptions(mail)))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m, _ = send(t, m, downKey)

	m, _ = send(t, m, key('x'))
	_, _ = send(t, m, enterKey)

	calls := mail.closeCalls()
	require.Len(t, calls, 1)
	require.Contains(t, []int64{7, 8}, calls[0].id, "a letter of the lunch thread")
}

func TestHelpNamesCloseKey(t *testing.T) {
	m := start(t, New(samOptions(twoLetters())))
	m, _ = send(t, m, key('?'))
	require.Contains(t, m.View().Content, "Close the thread")
}
