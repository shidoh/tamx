package localstore

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var samAtWork = DraftKey{Account: "work", Server: "https://tamx.example.test", User: "sam"}

func letterDraft(body string) Draft {
	return Draft{To: []string{"jack", "dev"}, Subject: "Deploy", Body: body, Kind: "request"}
}

// draftFiles are the names in the drafts folder.
func draftFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

func TestDraftRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data", "drafts")
	file := filepath.Join(t.TempDir(), "a.txt")
	want := Draft{Subject: "Re: db <schema>", Body: "one\n\tдва\n", Attach: []string{file}, Kind: "request",
		Reply: &DraftReply{ID: 3, All: true, Shown: []string{"sam", "jack"}}}

	require.NoError(t, NewDrafts(dir).Save(samAtWork, 1, want)())
	got, err := NewDrafts(dir).Load(samAtWork)()

	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Len(t, draftFiles(t, dir), 1, "no temporary file stays")
}

func TestMissingDraft(t *testing.T) {
	_, err := NewDrafts(filepath.Join(t.TempDir(), "none")).Load(samAtWork)()
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestDraftIsKeyedByAccountServerAndUser(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, NewDrafts(dir).Save(samAtWork, 1, letterDraft("secret"))())

	for _, other := range []DraftKey{
		{Account: "home", Server: samAtWork.Server, User: "sam"},
		{Account: "work", Server: "https://other.example.test", User: "sam"},
		{Account: "work", Server: samAtWork.Server, User: "jack"},
		{Account: "wor", Server: "k" + samAtWork.Server, User: "sam"},
		{Account: "../work", Server: samAtWork.Server, User: "../../sam"},
	} {
		_, err := NewDrafts(dir).Load(other)()
		require.ErrorIs(t, err, fs.ErrNotExist, "%+v", other)
	}
	require.NoError(t, NewDrafts(dir).Save(DraftKey{Account: "../x", Server: "/", User: "../../y"}, 1, letterDraft("b"))())
	require.Len(t, draftFiles(t, dir), 2, "a strange name stays inside the folder")
}

func TestDraftFileTellsNoServerAddress(t *testing.T) {
	dir := t.TempDir()
	key := DraftKey{Account: "work", Server: "https://sam:hunter2@tamx.example.test", User: "sam"}
	require.NoError(t, NewDrafts(dir).Save(key, 1, letterDraft("b"))())

	name := draftFiles(t, dir)[0]
	raw, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	require.NotContains(t, name+string(raw), "hunter2")
}

// The commands of the TUI run in any order; what reaches the disk is the order they were asked in.
func TestDraftWritesKeepTheirOrder(t *testing.T) {
	d := NewDrafts(t.TempDir())
	older := d.Save(samAtWork, 1, letterDraft("older"))
	newer := d.Save(samAtWork, 1, letterDraft("newer"))
	require.NoError(t, newer())
	require.NoError(t, older())
	got, err := d.Load(samAtWork)()
	require.NoError(t, err)
	require.Equal(t, "newer", got.Body)

	late := d.Save(samAtWork, 1, letterDraft("late"))
	require.NoError(t, d.Remove(samAtWork, 1, false)())
	require.NoError(t, late())
	_, err = d.Load(samAtWork)()
	require.ErrorIs(t, err, fs.ErrNotExist, "a late write does not bring a removed draft back")
}

func TestLoadSeesARemovalAskedBefore(t *testing.T) {
	d := NewDrafts(t.TempDir())
	require.NoError(t, d.Save(samAtWork, 1, letterDraft("sent"))())
	_ = d.Remove(samAtWork, 1, false) // its command has not run yet

	_, err := d.Load(samAtWork)()
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestFlushFinishesWhatWasAsked(t *testing.T) {
	d := NewDrafts(t.TempDir())
	_ = d.Save(samAtWork, 1, letterDraft("kept"))
	d.Flush()
	got, err := NewDrafts(d.dir).Load(samAtWork)()
	require.NoError(t, err)
	require.Equal(t, "kept", got.Body)
}

func TestRemoveLeavesTheDraftOfAnotherLetter(t *testing.T) {
	d := NewDrafts(t.TempDir())
	require.NoError(t, d.Save(samAtWork, 1, letterDraft("old"))())

	require.NoError(t, d.Remove(samAtWork, 2, false)())
	_, err := d.Load(samAtWork)()
	require.NoError(t, err, "letter 2 was never saved, so the draft is not its own")

	require.NoError(t, d.Remove(samAtWork, 2, true)(), "unless letter 2 was restored from it")
	_, err = d.Load(samAtWork)()
	require.ErrorIs(t, err, fs.ErrNotExist)
}

func TestDamagedDraftsAreNotLoaded(t *testing.T) {
	d := NewDrafts(t.TempDir())
	require.NoError(t, d.Save(samAtWork, 1, letterDraft("b"))())
	path := filepath.Join(d.dir, draftFiles(t, d.dir)[0])

	for name, content := range map[string]string{
		"empty":         "",
		"cut":           `{"version":1,"subject":"De`,
		"other version": `{"version":2,"subject":"Deploy","kind":"info"}`,
		"bad kind":      `{"version":1,"subject":"Deploy","kind":"order"}`,
		"bad reply":     `{"version":1,"subject":"Deploy","kind":"info","reply":{"id":0}}`,
		"trailing data": `{"version":1,"subject":"Deploy","kind":"info"}{}`,
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			_, err := d.Load(samAtWork)()
			require.ErrorIs(t, err, ErrDraftDamaged)
			require.FileExists(t, path)
		})
	}

	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat(" ", maxDraftBytes+1)), 0o600))
	_, err := d.Load(samAtWork)()
	require.ErrorIs(t, err, ErrDraftTooLarge)

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0o700))
	_, err = d.Load(samAtWork)()
	require.ErrorIs(t, err, ErrDraftDamaged, "a folder in its place")
}

func TestOversizedLetterIsNotSaved(t *testing.T) {
	d := NewDrafts(t.TempDir())
	require.NoError(t, d.Save(samAtWork, 1, letterDraft("small"))())
	require.ErrorIs(t, d.Save(samAtWork, 1, letterDraft(strings.Repeat("x", maxDraftBytes)))(), ErrDraftTooLarge)
	got, err := d.Load(samAtWork)()
	require.NoError(t, err)
	require.Equal(t, "small", got.Body, "the last one that fits stays")
}

// A relative path would name another file once tamx runs in another folder.
func TestDraftKeepsAbsoluteAttachmentPaths(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	wd, err := os.Getwd()
	require.NoError(t, err)
	d := NewDrafts(filepath.Join(wd, "drafts"))
	require.NoError(t, d.Save(samAtWork, 1, Draft{Attach: []string{"a.txt"}, Kind: "info"})())

	t.Chdir(t.TempDir())
	got, err := d.Load(samAtWork)()
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(wd, "a.txt")}, got.Attach)
}
