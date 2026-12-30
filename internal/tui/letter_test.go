package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

var (
	enterKey = tea.KeyPressMsg{Code: tea.KeyEnter}
	downKey  = tea.KeyPressMsg{Code: tea.KeyDown}
	escKey   = tea.KeyPressMsg{Code: tea.KeyEscape}
)

// twoLetters is an Inbox of two letters of one thread, and the newer one in full.
func twoLetters() *fakeMailbox {
	return &fakeMailbox{
		lists: inboxOf(
			api.Header{ID: 4, ThreadID: 3, From: "jack", To: []string{"sam"}, Groups: []string{"dev"}, Subject: "Re: db schema", CreatedAt: testDay},
			api.Header{ID: 3, ThreadID: 3, From: "sam", To: []string{"jack"}, Subject: "db schema", CreatedAt: testDay.Add(-time.Hour), Read: true},
		),
		letters: map[int64]api.Message{
			4: {ID: 4, ThreadID: 3, From: "jack", To: []string{"sam"}, Subject: "Re: db schema", Body: "looks good\nship it", CreatedAt: testDay},
			3: {ID: 3, ThreadID: 3, From: "sam", To: []string{"jack"}, Subject: "db schema", Body: "please look", CreatedAt: testDay.Add(-time.Hour)},
		},
	}
}

func TestCursorDoesNotMarkRead(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, downKey)
	_, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyUp})

	gets, marked := mail.readCalls()
	require.Empty(t, gets)
	require.Empty(t, marked)
}

func TestEnterOpensAndMarksRead(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, enterKey)

	gets, marked := mail.readCalls()
	require.Equal(t, []int64{4}, gets)
	require.Equal(t, []int64{4}, marked)
	content := ansi.Strip(m.View().Content)
	require.Contains(t, content, "From: jack")
	require.Contains(t, content, "To: sam")
	require.Contains(t, content, "Groups: dev")
	require.Contains(t, content, "Subject: Re: db schema")
	require.Contains(t, content, "2026-12-02 12:00")
	require.Contains(t, content, "ship it")
	require.NotContains(t, lineWith(t, content, "jack → sam"), unreadMark, "the row shows the letter read")
}

func TestOpeningClearsNewMark(t *testing.T) {
	mail := twoLetters()
	mail.lists = inboxOf(mail.lists["Inbox"].Messages[1])
	m := start(t, New(samOptions(mail)))
	mail.set(func(f *fakeMailbox) { f.lists = twoLetters().lists })
	m, _ = send(t, m, tickMsg{})
	require.True(t, m.(app).fresh[4])

	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyUp}) // the cursor stayed on letter 3
	m, _ = send(t, m, enterKey)

	require.False(t, m.(app).fresh[4])
}

func TestOpenFailureShowsStatusAndDoesNotMarkRead(t *testing.T) {
	mail := twoLetters()
	mail.getErr = &client.APIError{Status: 404, Message: "not found"}
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, enterKey)

	_, marked := mail.readCalls()
	require.Empty(t, marked)
	require.Contains(t, m.View().Content, "not found")
}

func TestLetterViewSanitizesBody(t *testing.T) {
	mail := twoLetters()
	mail.letters[4] = api.Message{ID: 4, ThreadID: 3, From: "jack\x1b[31m", To: []string{"sam\r"},
		Subject: "hi\u202e", Body: "hello\x1b]0;title\a world\rover", CreatedAt: testDay,
		Attachments: []api.AttachmentRef{{Name: "a\x1b[2J.txt", SHA256: "00", Size: 2}}}
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, enterKey)

	content := m.View().Content
	require.Contains(t, content, "hello")
	require.Contains(t, content, "world")
	for _, bad := range []string{"\x1b]0;", "\a", "\x1b[31m", "\x1b[2J", "\r", "\u202e"} {
		require.NotContains(t, content, bad)
	}
}

// letterPaneText is the screen below the line that starts the letter pane.
func letterPaneText(t *testing.T, m tea.Model) string {
	t.Helper()
	content := m.View().Content
	at := strings.Index(content, "From: ")
	require.GreaterOrEqual(t, at, 0, "a letter is open:\n%s", content)
	return content[at:]
}

func TestLateAnswerToEarlierOpenIsDropped(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))

	m, openFirst := m.Update(enterKey)
	m, _ = send(t, m, downKey)
	m, openSecond := m.Update(enterKey)
	m, _ = drive(t, m, openSecond)
	m, _ = drive(t, m, openFirst)

	require.Equal(t, int64(3), m.(app).open.msg.ID, "the letter opened last stays shown")
}

// withAttachment makes letter 4 of mail carry notes.txt and returns its content.
func withAttachment(mail *fakeMailbox) []byte {
	data := []byte("meeting notes")
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	l := mail.letters[4]
	l.Attachments = []api.AttachmentRef{{Name: "notes.txt", SHA256: sha, Size: int64(len(data))}}
	mail.letters[4] = l
	mail.blobs = map[string][]byte{sha: data}
	return data
}

func inboxDirOptions(t *testing.T, mail *fakeMailbox) (Options, string) {
	t.Helper()
	dir := t.TempDir()
	o := samOptions(mail)
	o.Accounts[0].InboxDir = dir
	return o, dir
}

func TestSaveAttachmentsWritesToInboxDir(t *testing.T) {
	mail := twoLetters()
	data := withAttachment(mail)
	o, dir := inboxDirOptions(t, mail)
	m := start(t, New(o))
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 200, Height: 40})
	m, _ = send(t, m, enterKey)
	require.Contains(t, m.View().Content, "notes.txt  13 B")

	m, _ = send(t, m, key('a'))
	m, _ = send(t, m, enterKey)

	files, err := filepath.Glob(filepath.Join(dir, "*-4-*", "notes.txt"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	got, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.Equal(t, data, got)
	require.Contains(t, m.View().Content, files[0], "the saved paths are shown")
}

func TestSaveWithoutInboxDirWritesNothing(t *testing.T) {
	mail := twoLetters()
	withAttachment(mail)
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)

	m, _ = send(t, m, key('a'))
	m, _ = send(t, m, enterKey)

	require.Contains(t, m.View().Content, "no inbox folder")
}

func TestNoDiskWritesWithoutSave(t *testing.T) {
	mail := twoLetters()
	withAttachment(mail)
	o, dir := inboxDirOptions(t, mail)
	m := start(t, New(o))

	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('a'))
	_, _ = send(t, m, escKey)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestEscReturnsFocusToList(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	require.Equal(t, focusLetter, m.(app).focus)

	m, _ = send(t, m, escKey)
	m, _ = send(t, m, downKey)

	require.Equal(t, focusList, m.(app).focus)
	require.Equal(t, 1, m.(app).cursor)
	require.Contains(t, ansi.Strip(m.View().Content), "From: jack", "the letter stays shown")
}

func TestOpenLetterOnNarrowTerminalDoesNotPanic(t *testing.T) {
	mail := twoLetters()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 12}, {Width: 1, Height: 1}, {Width: 10, Height: 3}} {
		m, _ = send(t, m, size)
		require.NotPanics(t, func() { m.View() })
	}
}

func TestLetterScrollsWithinItsLines(t *testing.T) {
	mail := twoLetters()
	var body []string
	for i := 1; i <= 50; i++ {
		body = append(body, fmt.Sprintf("line %02d", i))
	}
	l := mail.letters[4]
	l.Body = strings.Join(body, "\n")
	mail.letters[4] = l
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey)
	require.Contains(t, m.View().Content, "line 01")

	for range 100 {
		m, _ = send(t, m, downKey)
	}
	require.Contains(t, m.View().Content, "line 50")
	require.NotContains(t, m.View().Content, "line 01")

	m, _ = send(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	require.NotContains(t, m.View().Content, "line 50", "one key up moves back from the end, however far down was pressed")
}

func TestClosedHeaderLine(t *testing.T) {
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	require.Equal(t, "Closed: by jack 2026-12-07 12:00: created db1", closedHeader(&api.Closure{By: "jack", At: at, Note: "created\ndb1"}))
	require.Equal(t, "Closed: by jack 2026-12-07 12:00", closedHeader(&api.Closure{By: "jack", At: at}))
}

func TestTakenHeaderLine(t *testing.T) {
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	require.Equal(t, "Taken: by pete+cli.x 2026-12-07 12:00: on it", takenHeader(&api.Claim{By: "pete+cli.x", At: at, Note: "on it"}))
	require.Equal(t, "Taken: by you 2026-12-07 12:00", takenHeader(&api.Claim{By: "sam", At: at, Mine: true}))
}
