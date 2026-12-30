package localstore

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

func TestSaveEachGoesOnAfterAFailure(t *testing.T) {
	one, two, lost := []byte("one"), []byte("two"), []byte("lost")
	ref := func(name string, b []byte) api.AttachmentRef {
		return api.AttachmentRef{Name: name, SHA256: sum(b), Size: int64(len(b))}
	}
	m := msg(ref("1.txt", one), ref("lost.txt", lost), ref("2.txt", two))
	inbox := t.TempDir()

	got := SaveEach(context.Background(), inbox, m, newDL(one, two).fn)

	require.False(t, got.Complete())
	require.Len(t, got.Files, 3)
	for i, want := range map[int]string{0: "one", 2: "two"} {
		require.NoError(t, got.Files[i].Err)
		b, err := os.ReadFile(got.Files[i].Path)
		require.NoError(t, err)
		require.Equal(t, want, string(b))
	}
	require.Equal(t, "lost.txt", got.Files[1].Name)
	require.ErrorContains(t, got.Files[1].Err, "no such blob")
	require.Empty(t, got.Files[1].Path)
	dir := filepath.Dir(got.Files[0].Path)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2, "neither message.md nor a temporary file: %v", entries)

	got = SaveEach(context.Background(), inbox, m, newDL(one, two, lost).fn)
	require.True(t, got.Complete())
	require.Equal(t, filepath.Join(dir, "lost.txt"), got.Files[1].Path)
	require.FileExists(t, filepath.Join(dir, "message.md"))
}

func TestSaveEachNamesEveryFileWhenTheFolderFails(t *testing.T) {
	inbox := filepath.Join(t.TempDir(), "inbox")
	require.NoError(t, os.WriteFile(inbox, nil, 0o600))
	dl := newDL([]byte("x"))

	got := SaveEach(context.Background(), inbox, msg(api.AttachmentRef{Name: "x.txt", SHA256: sum([]byte("x")), Size: 1}), dl.fn)

	require.ErrorContains(t, got.LetterErr, "create message dir")
	require.ErrorContains(t, got.Files[0].Err, "create message dir")
	require.Zero(t, dl.calls, "nothing is downloaded for a folder that is not there")
}
