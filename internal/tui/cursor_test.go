package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
)

// numbered are letters with these ids, in this order, each with subject "letter <id>".
func numbered(ids ...int64) []api.Header {
	out := make([]api.Header, len(ids))
	for i, id := range ids {
		out[i] = api.Header{ID: id, ThreadID: id, From: "jack", To: []string{"sam"}, Subject: fmt.Sprintf("letter %d", id), CreatedAt: testDay}
	}
	return out
}

// under is the id of the letter under the list cursor.
func under(m tea.Model) int64 { return m.(app).list.Messages[m.(app).cursor].ID }

// arrive makes the Inbox and the Feed hold letters ids and polls.
func arrive(t *testing.T, m tea.Model, mail *fakeMailbox, ids ...int64) tea.Model {
	t.Helper()
	setLetters(mail, ids...)
	m, _ = send(t, m, tickMsg{})
	return m
}

func setLetters(mail *fakeMailbox, ids ...int64) {
	mail.set(func(f *fakeMailbox) {
		f.lists = inboxOf(numbered(ids...)...)
		f.lists[model.FolderAll] = f.lists[inboxFolder]
	})
}

func TestCursorStaysOnItsLetterAfterPoll(t *testing.T) {
	for _, folder := range []string{inboxFolder, feedView} {
		for down, want := range []int64{5, 4, 3} { // the first row too
			t.Run(fmt.Sprintf("%s/row %d", folder, down), func(t *testing.T) {
				mail := &fakeMailbox{}
				setLetters(mail, 5, 4, 3)
				o := samOptions(mail)
				o.StartFolder = folder
				m := start(t, New(o))
				for range down {
					m, _ = send(t, m, downKey)
				}

				m = arrive(t, m, mail, 7, 6, 5, 4, 3)
				require.Equal(t, want, under(m))
				m, _ = send(t, m, key('d'))
				_, _ = send(t, m, key('y'))

				deletes, _, _ := mail.actionCalls()
				require.Equal(t, []api.DeleteRequest{{IDs: []int64{want}}}, deletes)
			})
		}
	}
}

func TestCursorStaysNearWhenItsLetterIsGone(t *testing.T) {
	mail := &fakeMailbox{}
	setLetters(mail, 5, 4, 3)
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, downKey)

	m = arrive(t, m, mail, 5, 3)
	require.Equal(t, int64(3), under(m), "the letter that took the row")

	m = arrive(t, m, mail, 5)
	require.Equal(t, int64(5), under(m), "the last row when there are fewer")

	m = arrive(t, m, mail)
	require.Contains(t, m.View().Content, "(no letters)")
	m = arrive(t, m, mail, 9, 8)
	require.Equal(t, int64(9), under(m))
}

func TestCursorLetterStaysVisibleWhenListScrolls(t *testing.T) {
	mail := &fakeMailbox{}
	setLetters(mail, 5, 4, 3)
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 10})

	ids := []int64{}
	for id := int64(40); id >= 3; id-- {
		ids = append(ids, id)
	}
	m = arrive(t, m, mail, ids...)

	row := ansi.Strip(lineWith(t, m.View().Content, "letter 5"))
	require.Contains(t, row, "› ", "the row under the cursor is on screen")
}

func TestCursorIsNotCarriedToAnotherFolder(t *testing.T) {
	mail := &fakeMailbox{}
	setLetters(mail, 5, 4, 3)
	mail.lists[archiveFolder] = api.MessageList{Messages: numbered(8, 4)}
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, downKey)
	require.Equal(t, int64(4), under(m))

	m, _ = send(t, m, tabKey)
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey)

	require.Equal(t, archiveFolder, m.(app).folder)
	require.Equal(t, int64(8), under(m), "another folder opens on its first letter")
}

func TestCursorIsNotCarriedToAnotherAccount(t *testing.T) {
	one, two := &fakeMailbox{}, &fakeMailbox{}
	setLetters(one, 5, 4, 3)
	setLetters(two, 8, 4)
	o := samOptions(one)
	o.Accounts = append(o.Accounts, Account{Name: "home", Team: "other", Mail: two})
	m := start(t, New(o))
	m, _ = send(t, m, downKey)

	m, _ = send(t, m, key('A'))

	require.Equal(t, int64(8), under(m))
}

// Mail that comes while a thread is shown does not move the cursor to another letter on the
// way back; a folder opened from the thread starts on its first letter.
func TestCursorComesBackToItsLetterFromThread(t *testing.T) {
	mail := &fakeMailbox{threads: map[int64][]api.Header{4: numbered(4)}}
	setLetters(mail, 5, 4, 3)
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, key('t'))
	require.NotNil(t, m.(app).threadView)
	setLetters(mail, 7, 6, 5, 4, 3)
	mail.lists[archiveFolder] = api.MessageList{Messages: numbered(8, 4)}

	back, _ := send(t, m, escKey)
	require.Equal(t, int64(4), under(back))

	// esc, then another folder before the first one has loaded
	m, _ = m.Update(escKey)
	m, _ = m.Update(tabKey)
	m, _ = m.Update(downKey)
	m, _ = send(t, m, enterKey)
	require.Equal(t, archiveFolder, m.(app).folder)
	require.Equal(t, int64(8), under(m))
}

func TestDeleteQuestionNamesLetter(t *testing.T) {
	long := strings.Repeat("a very long subject ", 20)
	subjects := map[string]struct{ subject, shown string }{
		"short":    {"db schema", `#4 "db schema": Delete`},
		"long":     {long, `#4 "a very long`},
		"cyrillic": {strings.Repeat("длинная тема письма ", 20), `#4 "длинная тема`},
		"wide":     {strings.Repeat("会議の議事録", 30), `#4 "会議の議`},
		"escapes":  {"a\x1b[2J\nb‮c", `#4 "a [2J b c": Delete`},
		"empty":    {"", `#4: Delete`},
	}
	questions := map[rune]string{'d': "Delete this letter? y/N", 'D': "Delete for everyone? y/N"}
	for name, tt := range subjects {
		for k, question := range questions {
			for _, w := range []int{80, 60} {
				t.Run(fmt.Sprintf("%s/%c/%d", name, k, w), func(t *testing.T) {
					letter := api.Header{ID: 4, From: "jack", To: []string{"sam"}, Subject: tt.subject, CreatedAt: testDay}
					m := start(t, New(samOptions(&fakeMailbox{lists: inboxOf(letter)})))
					m, _ = send(t, m, tea.WindowSizeMsg{Width: w, Height: 24})

					m, _ = send(t, m, key(k))

					line := strings.TrimRight(lineWith(t, m.View().Content, question), " ")
					require.True(t, strings.HasPrefix(line, tt.shown), line)
					require.True(t, strings.HasSuffix(line, question), line)
					require.LessOrEqual(t, ansi.StringWidth(line), w)
				})
			}
		}
	}
}

func TestDeleteQuestionOnNarrowTerminalKeepsAnswer(t *testing.T) {
	mail := twoLetters()
	mail.lists = inboxOf(api.Header{ID: 123456, From: "jack", Subject: "db schema", CreatedAt: testDay})
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, key('D'))
	for w := 25; w <= 60; w++ {
		m, _ = send(t, m, tea.WindowSizeMsg{Width: w, Height: 24})
		require.Contains(t, m.View().Content, "Delete for everyone? y/N", "%d", w)
	}
}

func TestDeleteQuestionNamesOpenLetter(t *testing.T) {
	m := start(t, New(samOptions(twoLetters())))
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('d'))
	require.Contains(t, m.View().Content, `#4 "Re: db schema": Delete this letter? y/N`)
}
