//go:build !windows

package localstore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A draft is private mail: other local users must not read it, even in a folder that was open.
func TestDraftsAreOwnerOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "drafts")
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, NewDrafts(dir).Save(samAtWork, 1, letterDraft("secret"))())

	st, err := os.Stat(dir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), st.Mode().Perm())
	st, err = os.Stat(filepath.Join(dir, draftFiles(t, dir)[0]))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), st.Mode().Perm())
}
