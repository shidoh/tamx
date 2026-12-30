package tui

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

var (
	tabKey      = tea.KeyPressMsg{Code: tea.KeyTab}
	shiftTabKey = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	ctrlS       = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	ctrlE       = tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}
	ctrlC       = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
)

// fakeEditorEnv names the file the test binary edits when it runs as the editor.
const fakeEditorEnv = "TAMX_FAKE_EDITOR_FILE"

// fakeEditorExitEnv is the status the fake editor exits with after saving, 0 when unset.
const fakeEditorExitEnv = "TAMX_FAKE_EDITOR_EXIT"

// TestMain lets the test binary stand in for the editor of TestEditorRoundTrip: run with
// fakeEditorEnv naming a file, it expects the draft "draft" there and replaces it with "hello".
func TestMain(m *testing.M) {
	if path := os.Getenv(fakeEditorEnv); path != "" {
		os.Exit(fakeEditor(path))
	}
	os.Exit(m.Run())
}

func fakeEditor(path string) int {
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "draft" {
		return 1
	}
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		return 1
	}
	status, _ := strconv.Atoi(os.Getenv(fakeEditorExitEnv)) // unset: 0
	return status
}

// composeMailbox has twoLetters, a directory and a send answer.
func composeMailbox() *fakeMailbox {
	mail := twoLetters()
	mail.dir = api.Directory{
		Users:     []string{"jack", "pete", "sam"},
		Groups:    map[string][]string{"dev": {"jack", "sam"}},
		Endpoints: map[string][]string{"jack": {"cli.laptop"}},
	}
	mail.sent = api.MessageRef{ID: 7, ThreadID: 7}
	return mail
}

// compose opens a new letter and fills To, Subject, Attach and Body.
func compose(t *testing.T, m tea.Model, to, subject, attach, body string) tea.Model {
	t.Helper()
	m, _ = send(t, m, key('c'))
	for _, text := range []string{to, subject, attach} {
		m = typeText(t, m, text)
		m, _ = send(t, m, enterKey)
	}
	return typeText(t, m, body)
}

func TestComposeSendsRequest(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))
	mail.listCalls()

	m = compose(t, m, "jack, pete", "Deploy", "", "done at noon")
	m, _ = send(t, m, ctrlS)

	_, sends, _ := mail.sendCalls()
	require.Equal(t, []api.SendRequest{{To: []string{"jack", "pete"}, Subject: "Deploy", Body: "done at noon",
		Kind: "info", Client: "cli"}}, sends)
	require.Nil(t, m.(app).compose, "the form closes after a send")
	require.Contains(t, m.View().Content, "Sent acme#7")
	require.NotEmpty(t, mail.listCalls(), "the view reloads after a send")
}

func TestComposeBodyKeepsNewlines(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))

	m = compose(t, m, "jack", "Notes", "", "one")
	m, _ = send(t, m, enterKey)
	m = typeText(t, m, "two")
	m, _ = send(t, m, backspaceKey)
	m, _ = send(t, m, ctrlS)

	_, sends, _ := mail.sendCalls()
	require.Len(t, sends, 1)
	require.Equal(t, "one\ntw", sends[0].Body)
}

func TestComposeRefusesLetterWithoutRecipient(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))

	m = compose(t, m, "", "Deploy", "", "done")
	m, _ = send(t, m, ctrlS)

	_, sends, _ := mail.sendCalls()
	require.Empty(t, sends)
	require.NotNil(t, m.(app).compose)
	require.Contains(t, m.View().Content, "a recipient is required")
}

func TestReplySetsInReplyToAndReplyAll(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, downKey)
	m, _ = send(t, m, enterKey) // letter 3, "db schema", from sam to jack

	m, _ = send(t, m, key('r'))
	require.Contains(t, m.View().Content, "To: sam, jack")
	m = typeText(t, m, "agreed")
	m, _ = send(t, m, ctrlS)

	_, sends, _ := mail.sendCalls()
	id := int64(3)
	require.Equal(t, []api.SendRequest{{Subject: "Re: db schema", Body: "agreed", Kind: "info", Client: "cli",
		InReplyTo: &id, ReplyAll: true}}, sends)
}

func TestReplyToSenderOnly(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, enterKey) // letter 4, "Re: db schema", from jack

	m, _ = send(t, m, key('R'))
	require.Contains(t, m.View().Content, "To: jack")
	m = typeText(t, m, "ok")
	m, _ = send(t, m, shiftTabKey)
	m, _ = send(t, m, shiftTabKey)
	m, _ = send(t, m, shiftTabKey) // To of a reply cannot be reached
	m = typeText(t, m, "!")
	m, _ = send(t, m, ctrlS)

	_, sends, _ := mail.sendCalls()
	id := int64(4)
	require.Equal(t, []api.SendRequest{{Subject: "Re: db schema!", Body: "ok", Kind: "info", Client: "cli",
		InReplyTo: &id}}, sends, "a subject starting with Re: is kept; the subject is the first field")
}

func TestReplyNeedsOpenLetter(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))

	m, _ = send(t, m, key('r'))

	require.Nil(t, m.(app).compose)
}

func TestCompleteRecipientFromDirectory(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))
	m, _ = send(t, m, key('c'))
	m, _ = send(t, m, key('J'))
	m, _ = send(t, m, key('a'))

	m, _ = send(t, m, tabKey)
	require.Equal(t, "jack", m.(app).compose.to)
	m, _ = send(t, m, tabKey)
	require.Equal(t, "jack+cli.laptop", m.(app).compose.to, "tab cycles the matches")
	m, _ = send(t, m, tabKey)
	require.Equal(t, "jack", m.(app).compose.to)

	m = typeText(t, m, ", d")
	m, _ = send(t, m, tabKey)
	require.Equal(t, "jack, dev", m.(app).compose.to, "groups complete too")
}

func TestCompletionTabMovesOnWithoutMatch(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))
	m, _ = send(t, m, key('c'))
	m = typeText(t, m, "zed")

	m, _ = send(t, m, tabKey)
	m = typeText(t, m, "Hi")

	c := m.(app).compose
	require.Equal(t, "zed", c.to)
	require.Equal(t, "Hi", c.subject)
}

func TestCompletionSanitizesDirectoryNames(t *testing.T) {
	mail := composeMailbox()
	mail.dir.Users = append(mail.dir.Users, "pe\x1b[2Jter", "pe‮admin")
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, key('c'))
	m = typeText(t, m, "pe")

	m, _ = send(t, m, tabKey)

	view := m.View().Content
	require.NotContains(t, view, "\x1b[2J")
	require.NotContains(t, view, "‮")
	require.Contains(t, view, "pete")
}

func TestEditorRoundTrip(t *testing.T) {
	var edited string
	opts := samOptions(composeMailbox())
	opts.Editor = func(path string) *exec.Cmd {
		edited = path
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), fakeEditorEnv+"="+path)
		return c
	}
	a := start(t, New(opts)).(app)
	a.execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
	m := compose(t, a, "jack", "Notes", "", "draft")

	m, _ = send(t, m, ctrlE)

	require.Equal(t, "hello", m.(app).compose.body)
	require.NotEmpty(t, edited)
	require.NoFileExists(t, edited)
}

func TestEditorFromEnvironment(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}
	args := func(getenv func(string) string, goos string) []string {
		return editorCommand(getenv, goos, "/tmp/letter.txt").Args
	}

	require.Equal(t, []string{"code", "-w", "/tmp/letter.txt"},
		args(env(map[string]string{"VISUAL": "code -w", "EDITOR": "nano"}), "linux"))
	require.Equal(t, []string{"nano", "/tmp/letter.txt"}, args(env(map[string]string{"EDITOR": "nano"}), "linux"))
	require.Equal(t, []string{"vi", "/tmp/letter.txt"}, args(env(nil), "darwin"))
	require.Equal(t, []string{"notepad", "/tmp/letter.txt"}, args(env(nil), "windows"))
}

func TestSendErrorKeepsForm(t *testing.T) {
	mail := composeMailbox()
	mail.sendErr = unknownDelivery()
	m := start(t, New(samOptions(mail)))

	m = compose(t, m, "jack", "Deploy", "", "done")
	m, _ = send(t, m, ctrlS)

	c := m.(app).compose
	require.NotNil(t, c)
	require.Equal(t, []string{"jack", "Deploy", "done"}, []string{c.to, c.subject, c.body})
	require.Contains(t, m.View().Content, "check the Sent folder before sending again")
	require.NotContains(t, m.View().Content, "Sent acme#")
}

func TestSendRefusalKeepsForm(t *testing.T) {
	mail := composeMailbox()
	mail.sendErr = &client.APIError{Status: 400, Message: "unknown recipient zed"}
	m := start(t, New(samOptions(mail)))

	m = compose(t, m, "zed", "Deploy", "", "done")
	m, _ = send(t, m, ctrlS)

	require.NotNil(t, m.(app).compose)
	require.Contains(t, m.View().Content, "unknown recipient zed")
}

func TestAttachmentUploadedBeforeSend(t *testing.T) {
	mail := composeMailbox()
	mail.version = api.VersionInfo{MaxAttachment: 1024}
	m := start(t, New(samOptions(mail)))
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")

	m = compose(t, m, "jack", "Logs", a+", "+b, "")
	m, _ = send(t, m, ctrlS)

	uploads, sends, order := mail.sendCalls()
	require.Equal(t, []uploaded{{path: a, maxSize: 1024}, {path: b, maxSize: 1024}}, uploads)
	require.Equal(t, []string{"upload " + a, "upload " + b, "send"}, order)
	require.Len(t, sends, 1)
	require.Equal(t, []api.AttachmentRef{{Name: "a.txt", SHA256: "sha-a.txt"}, {Name: "b.txt", SHA256: "sha-b.txt"}},
		sends[0].Attachments)
}

func TestComposeIsModal(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))
	m, _ = send(t, m, key('c'))

	m, cmd := m.Update(key('q'))
	require.Nil(t, cmd, "q types into the form, it does not quit")
	m, _ = send(t, m, key('d'))

	deletes, _, _ := mail.actionCalls()
	require.Empty(t, deletes)
	require.Equal(t, "qd", m.(app).compose.to)
}

func TestComposeEscDiscards(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))

	m, _ = send(t, m, key('c'))
	m, _ = send(t, m, escKey)
	require.Nil(t, m.(app).compose, "an empty form closes without asking")

	m = compose(t, m, "jack", "", "", "")
	m, _ = send(t, m, escKey)
	require.Contains(t, m.View().Content, "Discard letter? y/N")
	m, _ = send(t, m, key('n'))
	require.NotNil(t, m.(app).compose)
	require.Equal(t, "jack", m.(app).compose.to)
	require.NotContains(t, m.View().Content, "Discard letter?")

	m, _ = send(t, m, escKey)
	m, _ = send(t, m, key('y'))
	require.Nil(t, m.(app).compose)
	_, sends, _ := mail.sendCalls()
	require.Empty(t, sends)
}

func TestReplyEscWithoutTypingCloses(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('r'))

	m, _ = send(t, m, escKey)

	require.Nil(t, m.(app).compose, "the prefilled subject of a reply is not typing")
}

// unknownDelivery is the error SendRetry gives when nobody knows whether the letter went out.
func unknownDelivery() error {
	cause := &url.Error{Op: "Post", URL: "https://mail.example/api/v1/messages", Err: errors.New("EOF")}
	return fmt.Errorf("%w: delivery status unknown; check the Sent folder before sending again", cause)
}

func TestComposeRendersOnShortTerminals(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {40, 8}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			mail := composeMailbox()
			mail.sendErr = unknownDelivery()
			m := start(t, New(samOptions(mail)))
			m, _ = send(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})

			m = compose(t, m, "jack", "Deploy", "", "done\nat\nnoon")
			_ = m.View()
			m, _ = send(t, m, ctrlS)
			_ = m.View()

			require.NotNil(t, m.(app).compose, "the draft survives")
		})
	}
}

func TestComposeRendersAtEverySize(t *testing.T) {
	mail := composeMailbox()
	mail.sendErr = unknownDelivery()
	m := start(t, New(samOptions(mail)))
	m = compose(t, m, "jack", "Deploy", "", "done\nat\nnoon")
	m, _ = send(t, m, ctrlS)

	for w := 1; w <= 40; w += 3 {
		for h := 1; h <= 14; h++ {
			sized, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			require.NotPanics(t, func() { _ = sized.View() }, "%dx%d", w, h)
		}
	}
}

func TestSentNoticeSanitizesTeam(t *testing.T) {
	mail := composeMailbox()
	mail.me = api.Me{Name: "sam", Team: "ac\x1b[2Jme"}
	opts := samOptions(mail)
	opts.Accounts[0].Team = "" // the team comes from /me
	m := start(t, New(opts))

	m = compose(t, m, "jack", "Deploy", "", "done")
	m, _ = send(t, m, ctrlS)

	view := m.View().Content
	require.NotContains(t, view, "\x1b[2J")
	require.Contains(t, view, "Sent ac")
	require.Contains(t, view, "me#7")
}

func TestUploadFailureKeepsForm(t *testing.T) {
	mail := composeMailbox()
	mail.uploadErr = errors.New("open /tmp/missing.txt: no such file or directory")
	m := start(t, New(samOptions(mail)))

	m = compose(t, m, "jack", "Logs", "/tmp/missing.txt", "see file")
	m, _ = send(t, m, ctrlS)

	_, sends, _ := mail.sendCalls()
	require.Empty(t, sends, "nothing is sent when an upload fails")
	c := m.(app).compose
	require.NotNil(t, c)
	require.Equal(t, []string{"jack", "Logs", "/tmp/missing.txt", "see file"}, []string{c.to, c.subject, c.attach, c.body})
	require.False(t, c.sending)
	require.Contains(t, m.View().Content, "no such file or directory")
}

func TestRepeatedSendWhileSendingSendsOnce(t *testing.T) {
	mail := composeMailbox()
	m := start(t, New(samOptions(mail)))
	m = compose(t, m, "jack", "Deploy", "", "done")

	m, first := m.Update(ctrlS)
	require.NotNil(t, first)
	m, second := m.Update(ctrlS)
	require.Nil(t, second, "a second ctrl+s while sending does nothing")
	m, _ = drive(t, m, first)

	_, sends, _ := mail.sendCalls()
	require.Len(t, sends, 1)
	require.Nil(t, m.(app).compose)
}

func TestSendErrorStaysVisibleOnShortTerminals(t *testing.T) {
	for _, h := range []int{8, 9, 10, 11, 12} {
		t.Run(fmt.Sprintf("40x%d", h), func(t *testing.T) {
			mail := composeMailbox()
			mail.sendErr = unknownDelivery()
			m := start(t, New(samOptions(mail)))
			m, _ = send(t, m, tea.WindowSizeMsg{Width: 40, Height: h})

			m = compose(t, m, "jack", "Deploy", "", "done\nat\nnoon")
			m, _ = send(t, m, ctrlS)

			view := m.View().Content
			require.Contains(t, view, "Sent folder")
			require.Contains(t, view, "before sending again")
			if h >= 12 {
				require.Contains(t, view, "Body:")
			}
		})
	}
}

// quitDraftQuestion is what ctrl+c asks where no drafts are kept, as in the options of samOptions.
const quitDraftQuestion = quitLostQuestion

// quits tells whether cmd ends the program.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestComposeCtrlCAsksBeforeLosingDraft(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))
	m = compose(t, m, "jack", "Deploy", "", "done")

	m, cmd := m.Update(ctrlC)
	require.False(t, quits(cmd))
	require.Contains(t, m.View().Content, quitDraftQuestion)

	m, _ = m.Update(key('x'))
	m, _ = m.Update(tea.PasteMsg{Content: "pasted"})
	require.Contains(t, m.View().Content, quitDraftQuestion, "other keys leave the question open")

	for _, no := range []tea.KeyPressMsg{key('n'), key('N'), enterKey, escKey} {
		m, cmd = m.Update(no)
		require.False(t, quits(cmd))
		require.NotContains(t, m.View().Content, quitDraftQuestion)
		require.Equal(t, "done", m.(app).compose.body)
		m, _ = m.Update(ctrlC)
	}

	for _, yes := range []tea.KeyPressMsg{key('y'), key('Y'), key('н'), ctrlC} {
		_, cmd = m.Update(yes)
		require.True(t, quits(cmd), "%s", yes)
	}
}

func TestComposeCtrlCQuitsEmptyFormAtOnce(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))
	m, _ = send(t, m, key('c'))
	_, cmd := m.Update(ctrlC)
	require.True(t, quits(cmd))

	m, _ = send(t, m, escKey)
	m, _ = send(t, m, enterKey)
	m, _ = send(t, m, key('r'))
	_, cmd = m.Update(ctrlC)
	require.True(t, quits(cmd), "the prefilled subject of a reply is not typing")
}

func TestComposeCtrlCOverDiscardQuestionAsksToQuit(t *testing.T) {
	m := start(t, New(samOptions(composeMailbox())))
	m = compose(t, m, "jack", "Deploy", "", "done")
	m, _ = send(t, m, escKey)

	m, cmd := m.Update(ctrlC)
	require.False(t, quits(cmd))
	require.Contains(t, m.View().Content, quitDraftQuestion)

	m, _ = send(t, m, key('n'))
	require.Equal(t, "done", m.(app).compose.body)
	require.NotContains(t, m.View().Content, "y/N", "no goes back to the draft, not to the other question")
}

func TestComposeCtrlCWhileSending(t *testing.T) {
	const question = "Letter is still being sent. Quit anyway? y/N"
	for name, sendErr := range map[string]error{"sent": nil, "failed": unknownDelivery()} {
		t.Run(name, func(t *testing.T) {
			mail := composeMailbox()
			mail.sendErr = sendErr
			m := start(t, New(samOptions(mail)))
			m = compose(t, m, "jack", "Deploy", "", "done")
			m, sending := m.Update(ctrlS)

			m, cmd := m.Update(ctrlC)
			require.False(t, quits(cmd))
			require.Contains(t, m.View().Content, question)
			_, cmd = m.Update(ctrlC)
			require.True(t, quits(cmd))
			m, _ = m.Update(key('n'))
			require.NotContains(t, m.View().Content, question)
			require.True(t, m.(app).compose.sending, "no lets the letter go on")
			m, _ = m.Update(ctrlC)

			m, _ = drive(t, m, sending) // the answer comes while the question is open

			if sendErr == nil {
				require.Nil(t, m.(app).compose)
				require.Contains(t, m.View().Content, "Sent acme#7")
				require.NotContains(t, m.View().Content, "y/N")
				return
			}
			require.Equal(t, "done", m.(app).compose.body)
			require.Contains(t, m.View().Content, quitDraftQuestion, "the letter is a draft again")
		})
	}
}
