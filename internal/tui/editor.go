package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// draftPattern names the temporary file the editor edits a letter body in.
const draftPattern = "tamx-letter-*.txt"

// editedMsg carries the body back from the editor; keepBody tells that there is none and the
// form keeps its own.
type editedMsg struct {
	gen      int
	letter   int64
	body     string
	keepBody bool
	err      error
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
	gen, letter := a.gen, a.compose.draft.letter
	return a, a.execProcess(a.editor(path), func(err error) tea.Msg {
		msg := readDraft(path, err)
		msg.gen, msg.letter = gen, letter
		return msg
	})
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

// readDraft reads the draft back however the editor ended and deletes the file. A file that
// cannot be read stays on disk and the error names it. An editor that never started left the
// body in the file as it was.
func readDraft(path string, runErr error) editedMsg {
	b, err := os.ReadFile(path)
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err // the path is named once, at the end
		}
		return editedMsg{keepBody: true, err: joinErrs(runErr, fmt.Errorf("%w; draft not read, see %s", err, path))}
	}
	// A failed editor that left the file empty may have died while saving it.
	msg := editedMsg{body: string(b), keepBody: runErr != nil && len(b) == 0, err: runErr}
	if err := os.Remove(path); err != nil {
		msg.err = joinErrs(runErr, fmt.Errorf("draft not deleted: %w", err))
	}
	return msg
}

// joinErrs is first, when there is one, and second as one line.
func joinErrs(first, second error) error {
	if first == nil {
		return second
	}
	return fmt.Errorf("%w; %w", first, second)
}

// onEdited puts the edited body into the form and says what went wrong, if anything.
func (a app) onEdited(msg editedMsg) app {
	if a.compose == nil || a.compose.draft.letter != msg.letter {
		return a
	}
	c := *a.compose
	c.err = ""
	if !msg.keepBody {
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
