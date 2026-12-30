package tui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

// editorModel is a compose form with the body "draft" whose editor is edit: it gets the path of
// the draft and answers as the run of the editor ended. path is set once the editor runs.
func editorModel(t *testing.T, edit func(path string) error) (m tea.Model, path *string) {
	t.Helper()
	path = new(string)
	opts := samOptions(composeMailbox())
	opts.Editor = func(p string) *exec.Cmd {
		*path = p
		return exec.Command("unused", p)
	}
	a := start(t, New(opts)).(app)
	a.execProcess = func(_ *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(edit(*path)) }
	}
	return compose(t, a, "jack", "Notes", "", "draft"), path
}

func TestEditorFailureKeepsTypedText(t *testing.T) {
	// Arrange: a real process that saves "hello" and exits with status 3
	opts := samOptions(composeMailbox())
	var edited string
	opts.Editor = func(path string) *exec.Cmd {
		edited = path
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), fakeEditorEnv+"="+path, fakeEditorExitEnv+"=3")
		return c
	}
	a := start(t, New(opts)).(app)
	a.execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
	m := compose(t, a, "jack", "Notes", "", "draft")

	m, _ = send(t, m, ctrlE)

	require.Equal(t, "hello", m.(app).compose.body)
	require.Contains(t, m.View().Content, "editor: exit status 3")
	require.NoFileExists(t, edited, "the text is in the form, the file is not needed")
}

func TestEditorNotStartedKeepsBody(t *testing.T) {
	opts := samOptions(composeMailbox())
	missing := filepath.Join(t.TempDir(), "no-such-editor")
	var draft string
	opts.Editor = func(path string) *exec.Cmd { draft = path; return exec.Command(missing, path) }
	a := start(t, New(opts)).(app)
	a.execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
	m := compose(t, a, "jack", "Notes", "", "draft")

	m, _ = send(t, m, ctrlE)

	require.Equal(t, "draft", m.(app).compose.body)
	require.Contains(t, m.View().Content, "no-such-editor")
	require.NoFileExists(t, draft)
}

func TestEditorFailureWithEmptiedFileKeepsBody(t *testing.T) {
	m, _ := editorModel(t, func(path string) error {
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		return errors.New("exit status 1")
	})

	m, _ = send(t, m, ctrlE)

	require.Equal(t, "draft", m.(app).compose.body, "a crash that cut the file does not cost the draft")
	require.Contains(t, m.View().Content, "editor: exit status 1")
}

func TestEditorMayEmptyBody(t *testing.T) {
	m, _ := editorModel(t, func(path string) error { return os.WriteFile(path, nil, 0o600) })

	m, _ = send(t, m, ctrlE)

	require.Empty(t, m.(app).compose.body)
}

func TestUnreadableDraftStaysOnDisk(t *testing.T) {
	for name, runErr := range map[string]error{"editor ok": nil, "editor failed": errors.New("exit status 1")} {
		t.Run(name, func(t *testing.T) {
			// a directory in place of the file cannot be read by anyone, root included
			m, path := editorModel(t, func(path string) error {
				require.NoError(t, os.Remove(path))
				require.NoError(t, os.Mkdir(path, 0o700))
				return runErr
			})
			t.Cleanup(func() { _ = os.Remove(*path) })

			m, _ = send(t, m, ctrlE)

			require.Equal(t, "draft", m.(app).compose.body)
			require.DirExists(t, *path, "what cannot be read is not deleted")
			require.Contains(t, m.(app).compose.err, *path)
			if runErr != nil {
				require.Contains(t, m.View().Content, "exit status 1")
			}
			m, _ = send(t, m, tea.WindowSizeMsg{Width: 300, Height: 24})
			require.Contains(t, m.View().Content, "draft not read, see "+*path)
		})
	}
}
