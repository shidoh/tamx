package tui

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// draftPattern names the temporary file the editor edits a letter body in.
const draftPattern = "tamx-letter-*.txt"

// editedMsg carries the body back from the editor.
type editedMsg struct {
	body string
	err  error
}

// editBody writes the body to a temporary file and opens it in the editor; the body comes
// back as an editedMsg.
func (a app) editBody() (app, tea.Cmd) {
	path, err := writeDraft(a.compose.body)
	if err != nil {
		c := *a.compose
		c.err = "editor: " + err.Error()
		a.compose = &c
		return a, nil
	}
	return a, a.execProcess(a.editor(path), func(err error) tea.Msg { return readDraft(path, err) })
}

// writeDraft saves body to a new temporary file, which only its owner can read.
func writeDraft(body string) (string, error) {
	f, err := os.CreateTemp("", draftPattern)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name()) // the write failed; that is the error to show
		return "", err
	}
	return f.Name(), nil
}

// readDraft reads the edited body back unless the editor failed, and deletes the file.
func readDraft(path string, runErr error) editedMsg {
	msg := editedMsg{err: runErr}
	if runErr == nil {
		b, err := os.ReadFile(path)
		msg = editedMsg{body: string(b), err: err}
	}
	if err := os.Remove(path); err != nil && msg.err == nil {
		msg.err = errors.New("draft not deleted: " + err.Error())
	}
	return msg
}

// onEdited puts the edited body into the form; when the editor failed the body stays as it was.
func (a app) onEdited(msg editedMsg) app {
	if a.compose == nil {
		return a
	}
	c := *a.compose
	c.err = ""
	if msg.body != "" || msg.err == nil {
		c.body = msg.body
	}
	if msg.err != nil {
		c.err = "editor: " + msg.err.Error()
	}
	a.compose = &c
	return a
}

// editor is the command that edits the draft at path.
func (a app) editor(path string) *exec.Cmd {
	if a.opts.Editor != nil {
		return a.opts.Editor(path)
	}
	return editorCommand(a.opts.Getenv, runtime.GOOS, path)
}

// editorCommand is $VISUAL, else $EDITOR (either may carry arguments), else vi, or notepad on
// Windows, run on path.
func editorCommand(getenv func(string) string, goos, path string) *exec.Cmd {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if f := strings.Fields(getenv(name)); len(f) > 0 {
			return exec.Command(f[0], append(f[1:], path)...)
		}
	}
	if goos == "windows" {
		return exec.Command("notepad", path)
	}
	return exec.Command("vi", path)
}
