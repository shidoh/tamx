package tui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

const (
	quitKeptQuestion = "Quit? The letter is kept as a draft. y/N"
	quitLostQuestion = "Draft not saved. Quit and lose it? y/N"
	restoreDeploy    = `Restore the saved draft "Deploy"? y/N`
)

// draftOptions is samOptions signed in as sam, with drafts kept in dir.
func draftOptions(mail *fakeMailbox, dir string) Options {
	mail.me = api.Me{Name: "sam", Team: "acme"}
	o := samOptions(mail)
	o.Accounts[0].Server = "https://acme.example.test"
	o.DraftDir, o.DraftDelay = dir, time.Millisecond
	return o
}

// openTUI starts a TUI whose drafts are in dir, as a new run of tamx would.
func openTUI(t *testing.T, dir string) (tea.Model, *fakeMailbox) {
	t.Helper()
	mail := composeMailbox()
	return start(t, New(draftOptions(mail, dir))), mail
}

// savedDraft is the path of the only file in dir.
func savedDraft(t *testing.T, dir string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	return files[0]
}

func requireNoDraft(t *testing.T, dir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	require.NoError(t, err)
	require.Empty(t, files)
}

// quitsAfter runs cmd and what follows from it as the program would and tells whether that
// ends the program.
func quitsAfter(t *testing.T, m tea.Model, cmd tea.Cmd) (tea.Model, bool) {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.QuitMsg:
			return m, true
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			var next tea.Cmd
			m, next = m.Update(msg)
			queue = append(queue, next)
		}
	}
	return m, false
}

func TestDraftSurvivesACrashAndIsRestored(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "log.txt")
	m, _ := openTUI(t, dir)
	m = compose(t, m, "jack, pete", "Deploy", file, "done at")
	m, _ = send(t, m, enterKey)
	m = typeText(t, m, "noon")
	_, _ = send(t, m, ctrlR)
	// nothing closes this TUI: the terminal is gone

	m, mail := openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	require.Contains(t, m.View().Content, restoreDeploy)
	m, _ = send(t, m, key('н')) // y in the Russian layout

	view := m.View().Content
	require.NotContains(t, view, "y/N")
	require.Contains(t, view, "Kind: request")
	_, _ = send(t, m, ctrlS)
	_, sends, _ := mail.sendCalls()
	require.Equal(t, []api.SendRequest{{To: []string{"jack", "pete"}, Subject: "Deploy", Body: "done at\nnoon",
		Kind: "request", Client: "cli", Attachments: []api.AttachmentRef{{Name: "log.txt", SHA256: "sha-log.txt"}}}}, sends)
	requireNoDraft(t, dir)

	m, _ = openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	require.NotContains(t, m.View().Content, "y/N", "a sent letter is not offered again")
}

func TestReplyDraftKeepsTheLetterItAnswers(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey) // letter 3, from sam to jack
	m, _ = send(t, m, key('r'))
	_ = typeText(t, m, "agreed")

	for name, open := range map[string][]tea.KeyPressMsg{
		"new letter":    {key('c')},
		"another reply": {enterKey, key('R')}, // to letter 4
	} {
		t.Run(name, func(t *testing.T) {
			m, mail := openTUI(t, dir)
			for _, k := range open {
				m, _ = send(t, m, k)
			}
			require.Contains(t, m.View().Content, `Restore the saved draft "Re: db schema"? y/N`)
			m, _ = send(t, m, key('y'))
			require.Contains(t, m.View().Content, "To: sam, jack  (reply to everyone)")
			mail.sendErr = errors.New("refused") // keeps the draft for the other case
			_, _ = send(t, m, ctrlS)
			_, sends, _ := mail.sendCalls()
			id := int64(3)
			require.Equal(t, []api.SendRequest{{Subject: "Re: db schema", Body: "agreed", Kind: "info", Client: "cli",
				InReplyTo: &id, ReplyAll: true}}, sends)
		})
	}
}

// A new letter restored from r still completes its recipients.
func TestNewLetterRestoredFromReplyKeyCompletes(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	_ = compose(t, m, "", "Deploy", "", "done")

	m, _ = openTUI(t, dir)
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('r'))
	m, _ = send(t, m, key('y'))
	m = typeText(t, m, "ja")
	m, _ = send(t, m, tabKey)
	require.Contains(t, m.View().Content, "To: jack")
	require.Contains(t, m.View().Content, "Subject: Deploy")
}

func TestRestoreNoKeepsTheOldDraftUntilNewText(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	_ = compose(t, m, "jack", "Deploy", "", "done")
	old, err := os.ReadFile(savedDraft(t, dir))
	require.NoError(t, err)

	m, _ = openTUI(t, dir)
	for _, no := range []tea.KeyPressMsg{key('n'), key('т'), enterKey, escKey} {
		m, _ = send(t, m, key('c'))
		require.Contains(t, m.View().Content, restoreDeploy, "asked for every new letter")
		m, _ = send(t, m, no)
		require.NotContains(t, m.View().Content, "y/N")
		require.NotContains(t, m.View().Content, "Deploy")
		if no != escKey { // esc has closed the form
			m, _ = send(t, m, ctrlR)
			m, _ = send(t, m, escKey)
		}
		require.Nil(t, m.(app).compose, "a form without text closes at once")
		now, err := os.ReadFile(savedDraft(t, dir))
		require.NoError(t, err)
		require.Equal(t, string(old), string(now))
	}

	m, _ = send(t, m, key('c'))
	m, _ = send(t, m, key('n'))
	_ = typeText(t, m, "p")
	now, err := os.ReadFile(savedDraft(t, dir))
	require.NoError(t, err)
	require.NotContains(t, string(now), "Deploy", "the new letter took the place of the old one")
}

func TestRestoreQuestionIgnoresOtherKeys(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	_ = compose(t, m, "jack", "Deploy", "", "done")

	m, _ = openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	m = typeText(t, m, "jack")
	m, _ = send(t, m, tea.PasteMsg{Content: "pasted"})
	require.Contains(t, m.View().Content, restoreDeploy)
	_, cmd := m.Update(ctrlC)
	require.True(t, quits(cmd), "nothing was typed")
	require.FileExists(t, savedDraft(t, dir))
}

// Keys typed before the disk answered are not lost.
func TestKeysTypedWhileLookingForADraftAreKept(t *testing.T) {
	m, _ := openTUI(t, t.TempDir())
	m, look := m.Update(key('c'))
	m, _ = m.Update(key('j'))
	m, _ = m.Update(tea.PasteMsg{Content: "ack"})
	m, _ = drive(t, m, look)
	require.Contains(t, m.View().Content, "To: jack")
}

func TestDraftRemovedOnlyWhenTheLetterWasSent(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		kept bool
	}{
		"sent":            {nil, false},
		"refused":         {&client.APIError{Status: 400, Message: "unknown recipient"}, true},
		"unknown outcome": {unknownDelivery(), true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			m, mail := openTUI(t, dir)
			mail.sendErr = c.err
			m = compose(t, m, "jack", "Deploy", "", "done")
			_, _ = send(t, m, ctrlS)

			m, _ = openTUI(t, dir)
			m, _ = send(t, m, key('c'))
			if c.kept {
				require.Contains(t, m.View().Content, restoreDeploy)
			} else {
				require.NotContains(t, m.View().Content, "y/N")
			}
		})
	}
}

// A letter sent before its first save is on disk while it is under way.
func TestDraftIsSavedBeforeSending(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	m, _ = m.Update(tea.PasteMsg{Content: "jack"})
	m, _ = m.Update(enterKey)
	m, _ = m.Update(tea.PasteMsg{Content: "Deploy"})
	m, _ = m.Update(enterKey)
	m, _ = m.Update(tea.PasteMsg{Content: "/tmp/a.txt"})
	requireNoDraft(t, dir)
	m, sending := m.Update(ctrlS)
	require.NotNil(t, sending)
	m.(app).drafts.Flush()
	require.FileExists(t, savedDraft(t, dir))
	_, _ = drive(t, m, sending)
	requireNoDraft(t, dir)
}

func TestDiscardRemovesTheDraft(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	m = compose(t, m, "jack", "Deploy", "", "done")
	m, _ = send(t, m, escKey)
	m, _ = send(t, m, key('n'))
	require.FileExists(t, savedDraft(t, dir))
	m, _ = send(t, m, escKey)
	_, _ = send(t, m, key('y'))
	requireNoDraft(t, dir)
}

func TestDiscardRemovesARestoredDraft(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	_ = compose(t, m, "jack", "Deploy", "", "done")
	m, _ = openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	m, _ = send(t, m, key('y'))
	m, _ = send(t, m, escKey)
	require.Contains(t, m.View().Content, "Discard letter? y/N")
	_, _ = send(t, m, key('y'))
	requireNoDraft(t, dir)
}

// Text that was typed and deleted again leaves no draft.
func TestEmptiedLetterLeavesNoDraft(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	m, _ = send(t, m, key('j'))
	require.FileExists(t, savedDraft(t, dir))
	_, _ = send(t, m, backspaceKey)
	requireNoDraft(t, dir)
}

// The write of a letter may still be under way when it is discarded.
func TestLateWriteDoesNotBringADiscardedDraftBack(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	m, tick := m.Update(key('j'))
	m, write := m.Update(tick())
	require.NotNil(t, write)
	m, _ = m.Update(escKey)
	m, _ = send(t, m, key('y'))
	_, _ = drive(t, m, write)
	requireNoDraft(t, dir)
}

func TestDraftIsNotShownToAnotherAccount(t *testing.T) {
	dir := t.TempDir()
	options := func() Options {
		o := draftOptions(composeMailbox(), dir)
		other := composeMailbox()
		other.me = api.Me{Name: "jack", Team: "club"}
		o.Accounts = append(o.Accounts, Account{Name: "home", Team: "club", Server: "https://club.example.test", Mail: other})
		return o
	}
	m := start(t, New(options()))
	m = compose(t, m, "jack", "Deploy", "", "done")
	_, quit := m.Update(ctrlC)
	require.NotNil(t, quit)

	m = start(t, New(options()))
	m, _ = send(t, m, key('A'))
	m, _ = send(t, m, key('c'))
	require.NotContains(t, m.View().Content, "y/N", "the draft is sam's at acme")
	m = typeText(t, m, "pete")
	m, _ = send(t, m, escKey)
	m, _ = send(t, m, key('y'))
	m, _ = send(t, m, key('A'))
	m, _ = send(t, m, key('c'))
	require.Contains(t, m.View().Content, restoreDeploy)

	// the same config name, but someone else is signed in now
	o := options()
	o.Accounts[0].Mail.(*fakeMailbox).me.Name = "pete"
	m = start(t, New(o))
	m, _ = send(t, m, key('c'))
	require.NotContains(t, m.View().Content, "y/N")
}

func TestQuitKeepsTheDraft(t *testing.T) {
	for name, yes := range map[string]tea.KeyPressMsg{"y": key('y'), "second ctrl+c": ctrlC} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			o := draftOptions(composeMailbox(), dir)
			o.DraftDelay = time.Hour // quitting does not wait for the timer
			m := start(t, New(o))
			m, _ = send(t, m, key('c'))
			for _, text := range []string{"jack", "Deploy"} {
				m, _ = m.Update(tea.PasteMsg{Content: text})
				m, _ = m.Update(enterKey)
			}
			requireNoDraft(t, dir)

			m, cmd := m.Update(ctrlC)
			require.Contains(t, m.View().Content, quitKeptQuestion)
			m, quit := quitsAfter(t, m, cmd)
			require.False(t, quit)
			m, cmd = m.Update(yes)
			_, quit = quitsAfter(t, m, cmd)
			require.True(t, quit)

			m, _ = openTUI(t, dir)
			m, _ = send(t, m, key('c'))
			require.Contains(t, m.View().Content, restoreDeploy)
		})
	}
}

// brokenDraftDir is a path no folder can be made at.
func brokenDraftDir(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	return filepath.Join(file, "drafts")
}

func TestUnwritableDraftSaysSoOnceAndGoesOn(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(draftOptions(mail, brokenDraftDir(t))))
	m, _ = send(t, m, key('c'))
	m = typeText(t, m, "j")
	require.Contains(t, m.View().Content, "Draft not saved: ")
	m = typeText(t, m, "ack")
	require.NotContains(t, m.View().Content, "Draft not saved", "said once")
	for _, text := range []string{"Deploy", "", "done"} {
		m, _ = send(t, m, enterKey)
		m = typeText(t, m, text)
	}

	m, _ = send(t, m, ctrlC)
	require.Contains(t, m.View().Content, quitLostQuestion)
	_, cmd := m.Update(key('y'))
	require.True(t, quits(cmd))
	m, _ = send(t, m, key('n'))
	m, _ = send(t, m, ctrlS)
	_, sends, _ := mail.sendCalls()
	require.Len(t, sends, 1)
	require.Contains(t, m.View().Content, "Sent acme#7")
}

// When the last save before quitting fails, the TUI stays and says that the letter would be lost.
func TestFailedSaveAtQuitAsksAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "drafts")
	m, _ := openTUI(t, dir)
	m = compose(t, m, "jack", "Deploy", "", "done")
	m, _ = send(t, m, ctrlC)
	require.Contains(t, m.View().Content, quitKeptQuestion)
	require.NoError(t, os.RemoveAll(dir))
	require.NoError(t, os.WriteFile(dir, nil, 0o600))

	m, cmd := m.Update(key('y'))
	m, quit := quitsAfter(t, m, cmd)
	require.False(t, quit)
	require.Contains(t, m.View().Content, quitLostQuestion)
	_, cmd = m.Update(key('y'))
	require.True(t, quits(cmd))
}

func TestDamagedDraftGivesANoticeAndAnEmptyForm(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	_ = compose(t, m, "jack", "Deploy", "", "done")
	require.NoError(t, os.WriteFile(savedDraft(t, dir), []byte(`{"version":1,"subj`), 0o600))

	m, mail := openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	require.Contains(t, m.View().Content, "Saved draft not loaded: the file is damaged")
	require.NotContains(t, m.View().Content, "y/N")
	m = typeText(t, m, "jack")
	require.NotContains(t, m.View().Content, "not loaded")
	m, _ = send(t, m, enterKey)
	m = typeText(t, m, "New")
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, enterKey)
	m = typeText(t, m, "text")
	_, _ = send(t, m, ctrlS)
	_, sends, _ := mail.sendCalls()
	require.Len(t, sends, 1)
}

func TestRestoredTextIsCleanedForDisplay(t *testing.T) {
	const evil = "a\x1b[2Jb\u202ec"
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	for range 3 {
		m, _ = send(t, m, tea.PasteMsg{Content: evil})
		m, _ = send(t, m, enterKey)
	}
	_, _ = send(t, m, tea.PasteMsg{Content: evil})

	m, _ = openTUI(t, dir)
	m, _ = send(t, m, key('c'))
	question := m.View().Content
	require.Contains(t, question, "Restore the saved draft")
	m, _ = send(t, m, key('y'))
	for _, view := range []string{question, m.View().Content} {
		require.NotContains(t, view, "\x1b[2J")
		require.NotContains(t, view, "\u202e")
	}
}

func TestRestoreQuestionStaysWholeOnNarrowScreens(t *testing.T) {
	dir := t.TempDir()
	m, _ := openTUI(t, dir)
	_ = compose(t, m, "jack", "A subject that is far longer than the line of a narrow terminal", "", "done")

	m, _ = openTUI(t, dir)
	m, _ = send(t, m, tea.WindowSizeMsg{Width: 50, Height: 20})
	m, _ = send(t, m, key('c'))
	require.Contains(t, m.View().Content, `Restore the saved draft "A subject`)
	require.Contains(t, m.View().Content, `…"? y/N`)
}

func TestDraftIsSavedBeforeTheEditorOpens(t *testing.T) {
	dir := t.TempDir()
	o := draftOptions(composeMailbox(), dir)
	o.DraftDelay = time.Hour
	o.Editor = func(path string) *exec.Cmd { return exec.Command("unused", path) }
	a := start(t, New(o)).(app)
	opened := false
	a.execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg {
			opened = true
			b, err := os.ReadFile(savedDraft(t, dir))
			require.NoError(t, err)
			require.Contains(t, string(b), "Deploy")
			require.NoError(t, os.WriteFile(c.Args[1], []byte("from the editor"), 0o600))
			return fn(nil)
		}
	}
	m, _ := send(t, a, key('c'))
	m, _ = m.Update(tea.PasteMsg{Content: "Deploy"})
	m, cmd := m.Update(ctrlE)
	for !opened { // run up to the editor; the hour-long timer comes after it
		require.NotNil(t, cmd)
		m, cmd = m.Update(cmd())
	}
	require.Equal(t, "from the editor", m.(app).compose.body)
}

func TestEditorOpensThoughTheDraftIsNotSaved(t *testing.T) {
	o := draftOptions(composeMailbox(), brokenDraftDir(t))
	o.Editor = func(path string) *exec.Cmd { return exec.Command("unused", path) }
	a := start(t, New(o)).(app)
	a.execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg {
			require.NoError(t, os.WriteFile(c.Args[1], []byte("from the editor"), 0o600))
			return fn(nil)
		}
	}
	m := compose(t, a, "jack", "Deploy", "", "draft")
	m, _ = send(t, m, ctrlE)
	require.Equal(t, "from the editor", m.(app).compose.body)
}

// Whose drafts to look for is known once the server has said who is signed in.
func TestDraftWaitsForTheSignedInUser(t *testing.T) {
	dir := t.TempDir()
	offline := func() (tea.Model, *fakeMailbox) {
		mail := composeMailbox()
		o := draftOptions(mail, dir)
		mail.meErr = errors.New("connection refused")
		return start(t, New(o)), mail
	}
	online := func(mail *fakeMailbox) { mail.set(func(f *fakeMailbox) { f.meErr = nil }) }

	m, mail := offline()
	m = compose(t, m, "jack", "Deploy", "", "done")
	requireNoDraft(t, dir)
	asked, _ := send(t, m, ctrlC)
	require.Contains(t, asked.View().Content, quitLostQuestion)
	online(mail)
	_, _ = send(t, m, tickMsg{})
	old, err := os.ReadFile(savedDraft(t, dir))
	require.NoError(t, err)
	require.Contains(t, string(old), "Deploy")

	m, mail = offline()
	m, _ = send(t, m, key('c'))
	online(mail)
	m, _ = send(t, m, tickMsg{})
	require.Contains(t, m.View().Content, restoreDeploy, "an empty form asks when the draft is found")

	m, mail = offline()
	m = compose(t, m, "pete", "Other", "", "text")
	online(mail)
	m, _ = send(t, m, tickMsg{})
	require.Contains(t, m.View().Content, `Saved draft "Deploy" is kept, so this letter is not saved`)
	m = typeText(t, m, "y")
	require.Equal(t, "texty", m.(app).compose.body, "typing goes on")
	m, _ = send(t, m, ctrlC)
	require.Contains(t, m.View().Content, quitLostQuestion)
	m, _ = send(t, m, key('n'))
	_, _ = send(t, m, ctrlS)
	now, err := os.ReadFile(savedDraft(t, dir))
	require.NoError(t, err)
	require.Equal(t, string(old), string(now), "sending the other letter leaves the draft")
}

// What the last message left unsaved is saved when the program ends by a signal.
func TestLetterIsKeptWhenTheProgramIsStopped(t *testing.T) {
	dir := t.TempDir()
	o := draftOptions(composeMailbox(), dir)
	o.DraftDelay = time.Hour
	m := start(t, New(o))
	m, _ = send(t, m, key('c'))
	m, _ = m.Update(tea.PasteMsg{Content: "jack"})

	keepLetter(m)

	b, err := os.ReadFile(savedDraft(t, dir))
	require.NoError(t, err)
	require.Contains(t, string(b), "jack")
}

func TestDraftBufferedTextPromptsBeforeLeaving(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{escKey, ctrlC} {
		t.Run(k.String(), func(t *testing.T) {
			m, _ := openTUI(t, t.TempDir())
			m, look := m.Update(key('c'))
			m, _ = m.Update(tea.PasteMsg{Content: "jack"})
			m, cmd := m.Update(k)
			require.False(t, quits(cmd))
			m, _ = drive(t, m, look)
			require.Contains(t, screen(m), "To: jack")
			require.Contains(t, screen(m), "y/N")
		})
	}
}

func TestLateEditorReplyCannotBecomeAnotherAccountsDraft(t *testing.T) {
	dir := t.TempDir()
	o := draftOptions(composeMailbox(), dir)
	other := composeMailbox()
	other.me = api.Me{Name: "jack", Team: "club"}
	o.Accounts = append(o.Accounts, Account{Name: "home", Team: "club", Server: "https://club.example.test", Mail: other})
	o.Editor = func(path string) *exec.Cmd { return exec.Command("unused", path) }
	a := start(t, New(o)).(app)
	a.execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg {
			require.NoError(t, os.WriteFile(c.Args[1], []byte("private"), 0o600))
			return fn(nil)
		}
	}
	m, _ := send(t, a, key('c'))
	m, edit := m.Update(ctrlE)
	result := edit()
	m, _ = send(t, m, escKey)
	m, _ = send(t, m, key('A'))
	m, _ = send(t, m, key('c'))
	m, _ = send(t, m, result)
	require.Empty(t, m.(app).compose.body)
	requireNoDraft(t, dir)
}
