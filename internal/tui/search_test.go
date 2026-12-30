package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

// searchable is an Inbox of letters 5, 4 and 3 and a search, whatever its words, that finds 9, 4
// and 2 in three folders.
func searchable() *fakeMailbox {
	mail := &fakeMailbox{letters: map[int64]api.Message{}, threads: map[int64][]api.Header{}}
	setLetters(mail, 5, 4, 3)
	found := numbered(9, 4, 2)
	for i, f := range []string{"ci", inboxFolder, sentFolder} {
		found[i].Folder = f
	}
	mail.lists[model.FolderAll] = api.MessageList{Messages: found, Total: len(found)}
	for _, h := range numbered(9, 5, 4, 3, 2) {
		mail.letters[h.ID] = api.Message{ID: h.ID, ThreadID: h.ThreadID, From: h.From, To: h.To, Subject: h.Subject, Body: fmt.Sprintf("body %d", h.ID), CreatedAt: h.CreatedAt}
		mail.threads[h.ID] = []api.Header{h}
	}
	return mail
}

// searchFor presses / and types query, then enter.
func searchFor(t *testing.T, m tea.Model, query string) tea.Model {
	t.Helper()
	m, _ = send(t, m, key('/'))
	m = typeText(t, m, query)
	m, _ = send(t, m, enterKey)
	return m
}

// searches are the words of the searches asked since the last call.
func searches(mail *fakeMailbox) []string {
	var out []string
	for _, o := range mail.listCalls() {
		if o.Search != "" {
			out = append(out, o.Search)
		}
	}
	return out
}

func screen(m tea.Model) string { return ansi.Strip(m.View().Content) }

func sized(t *testing.T, m tea.Model, w, h int) tea.Model {
	t.Helper()
	m, _ = send(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func TestSearchShowsFoundLettersOfEveryFolder(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 120, 30)
	mail.listCalls()

	m, _ = send(t, m, key('/'))
	m = typeText(t, m, "миграция базы")
	require.Contains(t, m.(app).statusLine(), "Search: миграция базы▏")
	m, _ = send(t, m, enterKey)

	require.Contains(t, mail.listCalls(), client.ListOptions{Folder: model.FolderAll, All: true, Limit: 50, Search: "миграция базы"})
	require.Equal(t, []int64{9, 4, 2}, ids(m.(app).list))
	require.Contains(t, screen(m), `Search "миграция базы" · 3 letters · esc back to Inbox`)
	require.Regexp(t, `ci .*letter 9`, lineWith(t, screen(m), "letter 9"), "the row names the folder")
}

func TestSearchPromptCancels(t *testing.T) {
	for name, query := range map[string]string{"empty": "", "spaces": "  ", "quotes": `""`} {
		t.Run(name, func(t *testing.T) {
			mail := searchable()
			m := start(t, New(samOptions(mail)))
			m = searchFor(t, m, query)
			require.Nil(t, m.(app).prompt)
			require.Equal(t, inboxFolder, m.(app).folder)
			require.Empty(t, searches(mail))
		})
	}
	mail := searchable()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, key('/'))
	m = typeText(t, m, "letter")
	m, _ = send(t, m, escKey)
	require.Nil(t, m.(app).prompt)
	require.Equal(t, int64(4), under(m))
	require.Empty(t, searches(mail))
}

func TestSearchRefusesShortWord(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 60, 24)

	m = searchFor(t, m, "дб")

	require.Contains(t, screen(m), `search words need at least 3 characters: "дб"`)
	require.Empty(t, searches(mail))

	m = typeText(t, m, "а")
	require.NotContains(t, screen(m), "at least 3", "typing clears the refusal")
	m, _ = send(t, m, enterKey)
	require.Equal(t, []string{"дба"}, searches(mail))
	require.Equal(t, []int64{9, 4, 2}, ids(m.(app).list))
}

func TestSearchPromptEdits(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 60, 24)
	m, _ = send(t, m, key('/'))
	m = typeText(t, m, strings.Repeat("длинное ", 20)+"конец.")
	require.Contains(t, m.View().Content, "конец.▏", "the end of a long search stays on screen")
	for range 400 {
		m, _ = send(t, m, backspaceKey)
	}
	m, _ = send(t, m, tea.PasteMsg{Content: "rollout\n\tplan\x1b[2J"})
	require.NotContains(t, m.View().Content, "\x1b[2J")
	for range 30 {
		m, _ = send(t, m, backspaceKey)
	}
	m, _ = send(t, m, tea.PasteMsg{Content: "rollout\n\tplan"})
	_, _ = send(t, m, enterKey)
	require.Equal(t, []string{"rollout plan"}, searches(mail))
}

func TestSearchOpensInRussianLayout(t *testing.T) {
	for name, k := range map[string]tea.KeyPressMsg{
		"legacy terminal": key('.'),
		"kitty terminal":  {Code: '.', Text: ".", BaseCode: '/'},
		"slash itself":    {Code: '\\', Text: "/", BaseCode: '\\', Mod: tea.ModShift},
	} {
		t.Run(name, func(t *testing.T) {
			m := start(t, New(samOptions(searchable())))
			m, _ = send(t, m, k)
			require.Contains(t, m.(app).statusLine(), "Search: ▏")
		})
	}
}

func TestSearchReturnsFromLetterThenToWhereItStarted(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 120, 30)
	m, _ = send(t, m, downKey)
	require.Equal(t, int64(4), under(m))
	m = searchFor(t, m, "letter")
	require.Equal(t, int64(9), under(m), "results open on the newest")

	m, _ = send(t, m, downKey)
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey)
	require.Contains(t, letterPaneText(t, m), "body 2")
	m, _ = send(t, m, escKey)
	require.Equal(t, int64(2), under(m))
	require.Contains(t, screen(m), `Search "letter"`)

	setLetters(mail, 7, 5, 4, 3)
	m, _ = send(t, m, escKey)
	require.Equal(t, inboxFolder, m.(app).folder)
	require.Equal(t, int64(4), under(m), "the letter the search started from, though mail came")
	require.NotContains(t, screen(m), "Search")
	require.NotContains(t, screen(m), "body 2")
}

func TestSearchStartedInOpenLetterReturnsToIt(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 120, 30)
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey)
	m = searchFor(t, m, "letter")
	require.NotContains(t, screen(m), "body 4", "the letter makes room for the results")

	m, _ = send(t, m, escKey)

	require.Contains(t, letterPaneText(t, m), "body 4")
	require.Equal(t, int64(4), under(m))
}

func TestSearchDeletedOriginLetterIsNotShownAgain(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 120, 30)
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey)
	m = searchFor(t, m, "letter")
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))
	setLetters(mail, 5, 3)

	m, _ = send(t, m, escKey)

	require.Nil(t, m.(app).open)
	require.Equal(t, int64(3), under(m))
	m, _ = send(t, m, downKey)
	require.Equal(t, focusList, m.(app).focus)
}

func TestSearchFromThreadsAndFeedReturnsThere(t *testing.T) {
	mail := twoThreads()
	m := start(t, New(threadsOptions(mail)))
	m, _ = send(t, m, downKey)
	m = searchFor(t, m, "schema")
	require.Contains(t, screen(m), "Search")
	m, _ = send(t, m, enterKey)
	require.Nil(t, m.(app).threadView, "enter opens a letter, not a thread")
	m, _ = send(t, m, escKey)
	m, _ = send(t, m, escKey)
	a := m.(app)
	require.Equal(t, threadsView, a.folder)
	require.Equal(t, int64(7), a.threads[a.cursor].ID)

	o := samOptions(mail)
	o.StartFolder = feedView
	m = start(t, New(o))
	m, _ = send(t, m, downKey)
	m = searchFor(t, m, "schema")
	m = sized(t, m, 120, 30)
	require.Contains(t, screen(m), "esc back to Feed")
	m, _ = send(t, m, escKey)
	require.Equal(t, feedView, m.(app).folder)
	require.Equal(t, int64(3), under(m))
}

func TestSearchAndThreadsNest(t *testing.T) {
	mail := searchable()
	mail.threads[4] = numbered(4, 6)
	mail.threads[9] = numbered(9, 10)
	m := sized(t, start(t, New(samOptions(mail))), 120, 30)
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, key('t'))
	m, _ = send(t, m, downKey)
	require.Equal(t, int64(6), under(m))

	m = searchFor(t, m, "letter")
	require.Contains(t, screen(m), "esc back to thread")
	m, _ = send(t, m, key('t')) // the thread of result 9
	require.Contains(t, screen(m), "esc back to search")
	m, _ = send(t, m, escKey)
	require.Equal(t, int64(9), under(m))
	require.Contains(t, screen(m), `Search "letter"`)
	m = searchFor(t, m, "another") // a search from results keeps the way back
	require.Contains(t, screen(m), `Search "another"`)

	m, _ = send(t, m, escKey)
	require.Equal(t, []int64{4, 6}, ids(m.(app).list))
	require.Equal(t, int64(6), under(m))
	m, _ = send(t, m, escKey)
	require.Equal(t, inboxFolder, m.(app).folder)
	require.Equal(t, int64(4), under(m))
}

func TestSearchResultsTakeLetterActions(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 120, 30)
	m = searchFor(t, m, "letter")
	mail.listCalls()

	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))
	require.Equal(t, []string{"letter"}, searches(mail), "the results reload after a change")
	m, _ = send(t, m, key('m'))
	m = typeText(t, m, "done")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('x'))
	m, _ = send(t, m, enterKey)
	deletes, moves, _ := mail.actionCalls()
	require.Equal(t, []api.DeleteRequest{{IDs: []int64{9}}}, deletes)
	require.Equal(t, []movedTo{{ids: []int64{9}, folder: "done"}}, moves)
	require.Equal(t, []threadCall{{id: 9}}, mail.closeCalls())

	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('r'))
	require.NotNil(t, m.(app).compose)
	m, _ = send(t, m, key('/'))
	require.Nil(t, m.(app).prompt, "the form takes / as text")
}

func TestSearchCursorStaysOnItsLetterAfterPoll(t *testing.T) {
	mail := searchable()
	m := sized(t, start(t, New(samOptions(mail))), 120, 30)
	m = searchFor(t, m, "letter")
	m, _ = send(t, m, downKey)
	mail.set(func(f *fakeMailbox) {
		f.lists = map[string]api.MessageList{model.FolderAll: {Messages: numbered(11, 9, 4, 2), Total: 4}}
	})

	m, _ = send(t, m, tickMsg{})

	require.Equal(t, int64(4), under(m))
	require.Contains(t, screen(m), "4 letters")
	require.True(t, isBold(lineWith(t, m.View().Content, "letter 11")), "a letter that came in is marked new")
}

func TestSearchFindsNothing(t *testing.T) {
	mail := searchable()
	mail.lists[model.FolderAll] = api.MessageList{}
	m := start(t, New(samOptions(mail)))
	m = searchFor(t, m, "nowhere")
	require.Contains(t, screen(m), `Search "nowhere" · 0 letters`)
	require.Contains(t, screen(m), "(nothing found)")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('d'))
	require.Nil(t, m.(app).prompt)
	m, _ = send(t, m, escKey)
	require.Equal(t, []int64{5, 4, 3}, ids(m.(app).list))
}

// firstFifty are the 50 newest of total letters.
func firstFifty(total int) api.MessageList {
	hs := make([]int64, 50)
	for i := range hs {
		hs[i] = int64(total - i)
	}
	return api.MessageList{Messages: numbered(hs...), Total: total}
}

func TestListsSayWhenTheyAreCut(t *testing.T) {
	mail := searchable()
	mail.lists[inboxFolder] = firstFifty(1234)
	mail.lists[model.FolderAll] = firstFifty(321)
	for _, w := range []int{60, 80, 120} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			m := sized(t, start(t, New(samOptions(mail))), w, 12)
			require.Contains(t, screen(m), "Inbox · 50 of 1234 letters")
			for range 60 {
				m, _ = send(t, m, downKey)
			}
			require.Contains(t, lineWith(t, screen(m), " 1185 "), "› ", "the last row is on screen under the title")

			m = searchFor(t, m, strings.Repeat("длинный запрос ", 5))
			require.Contains(t, screen(m), "50 of 321 letters", "a long query leaves room for the number")
			lines := strings.Split(m.View().Content, "\n")
			require.Len(t, lines, 12)
			for _, l := range lines {
				require.LessOrEqual(t, ansi.StringWidth(l), w, "line %q", l)
			}
			m, _ = send(t, m, enterKey)
			require.Contains(t, screen(m), "Subject:", "a letter opens below the title and its row")
		})
	}
	mail.lists[inboxFolder] = api.MessageList{Messages: numbered(5, 4), Total: 2}
	require.NotContains(t, screen(start(t, New(samOptions(mail)))), " letters", "a whole list needs no title")
}

func TestSearchFailureIsTold(t *testing.T) {
	for name, tt := range map[string]struct {
		err       error
		want, not string
	}{
		"old server": {&client.OldServerError{Server: "https://t", Version: "0.6.0", Feature: "search", Since: client.SearchSince}, "does not support search", "offline"},
		"refusal":    {&client.APIError{Status: 400, Code: "bad_selection", Message: "search words need at least 3 characters"}, "search words need at least 3", "offline"},
		"offline":    {errors.New("connection refused"), "offline, retrying: connection refused", "nothing found"},
	} {
		t.Run(name, func(t *testing.T) {
			mail := searchable()
			m := sized(t, start(t, New(samOptions(mail))), 120, 20)
			mail.set(func(f *fakeMailbox) { f.listErr = tt.err })
			m = searchFor(t, m, "letter")
			require.Contains(t, screen(m), tt.want)
			require.Contains(t, screen(m), "(search failed)")
			require.NotContains(t, screen(m), tt.not)

			mail.set(func(f *fakeMailbox) { f.listErr = nil })
			m, _ = send(t, m, escKey)
			require.Equal(t, []int64{5, 4, 3}, ids(m.(app).list))
			require.NotContains(t, screen(m), tt.want)
		})
	}
}

// pressed delivers k without running the commands that follow: their answers are still on the way.
func pressed(m tea.Model, k tea.KeyPressMsg) (tea.Model, tea.Cmd) { return m.Update(k) }

func TestSlowSearchAnswersAreDropped(t *testing.T) {
	// slow starts a search for "first" and holds its answer.
	slow := func(t *testing.T, o Options) (tea.Model, []tea.Msg) {
		m := start(t, New(o))
		m, _ = send(t, m, key('/'))
		m = typeText(t, m, "first")
		m, cmd := pressed(m, enterKey)
		require.Contains(t, screen(m), "searching…")
		answers := messagesOf(cmd)
		require.NotEmpty(t, answers)
		return m, answers
	}
	deliver := func(t *testing.T, m tea.Model, answers []tea.Msg) tea.Model {
		for _, msg := range answers {
			m, _ = send(t, m, msg)
		}
		return m
	}

	t.Run("a later search", func(t *testing.T) {
		mail := searchable()
		m, answers := slow(t, samOptions(mail))
		mail.lists[model.FolderAll] = api.MessageList{Messages: numbered(20), Total: 1}
		m = searchFor(t, m, "second")
		m = deliver(t, m, answers)
		require.Equal(t, []int64{20}, ids(m.(app).list))
		require.Contains(t, screen(m), `Search "second" · 1 letter `)
	})
	t.Run("back in the folder", func(t *testing.T) {
		m, answers := slow(t, samOptions(searchable()))
		m, _ = send(t, m, escKey)
		m = deliver(t, m, answers)
		require.Equal(t, []int64{5, 4, 3}, ids(m.(app).list))
	})
	t.Run("another account", func(t *testing.T) {
		o := samOptions(searchable())
		two := &fakeMailbox{}
		setLetters(two, 8)
		o.Accounts = append(o.Accounts, Account{Name: "home", Team: "other", Mail: two})
		m, answers := slow(t, o)
		m, _ = send(t, m, key('A'))
		m = deliver(t, m, answers)
		require.Equal(t, []int64{8}, ids(m.(app).list))
		require.Equal(t, inboxFolder, m.(app).folder)
	})
}

// A letter or a thread asked for before the search does not take the place of the results.
func TestSlowLetterAndThreadDoNotReplaceResults(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{enterKey, key('t')} {
		t.Run(k.String(), func(t *testing.T) {
			m := start(t, New(samOptions(searchable())))
			m, cmd := pressed(m, k)
			answers := messagesOf(cmd)
			require.NotEmpty(t, answers)
			m = searchFor(t, m, "letter")
			for _, msg := range answers {
				m, _ = send(t, m, msg)
			}
			require.Nil(t, m.(app).open)
			require.Equal(t, []int64{9, 4, 2}, ids(m.(app).list))
			require.Equal(t, focusList, m.(app).focus)
		})
	}
}

func TestSearchTextIsShownSafely(t *testing.T) {
	m := sized(t, start(t, New(samOptions(searchable()))), 120, 20)
	m, _ = send(t, m, key('/'))
	m, _ = send(t, m, tea.PasteMsg{Content: "boom\x1b[2J\u202exyz"})
	require.NotContains(t, m.View().Content, "\x1b[2J")
	require.NotContains(t, m.View().Content, "\u202e")
	m, _ = send(t, m, enterKey)
	require.Contains(t, screen(m), `Search "boom`)
	require.NotContains(t, m.View().Content, "\x1b[2J")
	require.NotContains(t, m.View().Content, "\u202e")
}

func TestOpeningFolderFromResultsEndsTheSearch(t *testing.T) {
	m := start(t, New(samOptions(searchable())))
	m = searchFor(t, m, "letter")
	m, _ = send(t, m, tabKey)
	m, _ = send(t, m, enterKey) // Inbox, where the search started
	require.Equal(t, inboxFolder, m.(app).folder)
	require.Equal(t, []int64{5, 4, 3}, ids(m.(app).list))
	m, _ = send(t, m, escKey)
	m, _ = send(t, m, escKey)
	require.Equal(t, []int64{5, 4, 3}, ids(m.(app).list))
}

func TestSearchKeyIsInHelpAndHints(t *testing.T) {
	m := sized(t, start(t, New(samOptions(searchable()))), 80, 24)
	lines := strings.Split(screen(m), "\n")
	last := lines[len(lines)-1]
	require.Contains(t, last, "/ search")
	require.Contains(t, last, "q quit", "the whole line fits")

	m, _ = send(t, m, key('?'))
	require.True(t, slices.ContainsFunc(strings.Split(screen(m), "\n"), func(l string) bool {
		return strings.HasPrefix(l, "│/ ") && strings.Contains(l, "Search")
	}))
}

func TestSearchAgainstRealServer(t *testing.T) {
	ctx := context.Background()
	sam, jack := realServer(t)
	_, err := sam.Send(ctx, api.SendRequest{To: []string{"jack"}, Subject: "План миграции", Body: "x", Kind: "info"})
	require.NoError(t, err)
	_, err = jack.Send(ctx, api.SendRequest{To: []string{"sam"}, Subject: "other", Body: "после миграции", Kind: "info"})
	require.NoError(t, err)
	_, err = jack.Send(ctx, api.SendRequest{To: []string{"sam"}, Subject: "lunch", Body: "x", Kind: "info"})
	require.NoError(t, err)
	m := start(t, New(Options{Accounts: []Account{{Name: "work", Team: "acme", Mail: sam}}, Poll: time.Millisecond}))
	m = sized(t, m, 120, 30)

	m = searchFor(t, m, "МИГРАЦ")

	require.Contains(t, screen(m), `Search "МИГРАЦ" · 2 letters · esc back to Threads`)
	require.Len(t, m.(app).list.Messages, 2)
	require.Equal(t, "other", m.(app).list.Messages[0].Subject, "newest first")
}

func TestSearchKeepsSaveResultForHiddenLetter(t *testing.T) {
	mail := searchable()
	withAttachment(mail)
	o, dir := inboxDirOptions(t, mail)
	m := sized(t, start(t, New(o)), 220, 40)
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('a'))
	m, save := pressed(m, enterKey)
	m = searchFor(t, m, "letter")
	m, _ = drive(t, m, save)
	m, _ = send(t, m, escKey)
	require.NotContains(t, screen(m), "saving…")
	require.Contains(t, screen(m), dir)
}

func TestSearchBackToLoadingThreadsHasNoActionTarget(t *testing.T) {
	m := start(t, New(threadsOptions(twoThreads())))
	m = searchFor(t, m, "schema")
	m, _ = pressed(m, escKey)
	require.Contains(t, screen(m), "loading…")
	m, _ = send(t, m, key('x'))
	require.Nil(t, m.(app).prompt, "cannot close an invisible thread")
	m, _ = send(t, m, enterKey)
	require.Nil(t, m.(app).threadView)
}

func TestSearchSlowLetterCannotRetargetDeleteInAnotherThread(t *testing.T) {
	m := start(t, New(samOptions(searchable())))
	m = searchFor(t, m, "letter")
	m, open := pressed(m, enterKey) // 9
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, key('t')) // 4
	require.Equal(t, int64(4), under(m))
	m, _ = drive(t, m, open)
	m, _ = send(t, m, key('d'))
	require.Equal(t, int64(4), m.(app).prompt.target.id)
}

func TestSearchOpeningDeletedLetterCannotReopenIt(t *testing.T) {
	m := start(t, New(samOptions(searchable())))
	m = searchFor(t, m, "letter")
	m, open := pressed(m, enterKey)
	reply := open()
	m, _ = send(t, m, key('d'))
	m, _ = send(t, m, key('y'))
	m, _ = send(t, m, reply)
	require.Nil(t, m.(app).open)
}

func TestSearchLastThreadRequestWins(t *testing.T) {
	m := start(t, New(samOptions(searchable())))
	m = searchFor(t, m, "letter")
	m, first := pressed(m, key('t'))
	m, _ = send(t, m, downKey)
	m, second := pressed(m, key('t'))
	m, _ = drive(t, m, first)
	m, _ = drive(t, m, second)
	require.Equal(t, int64(4), under(m))
}
