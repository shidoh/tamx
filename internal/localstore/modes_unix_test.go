//go:build !windows

package localstore

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
)

// Pre-publication review: saved letters are private mail, so other local users (the group, e.g.
// staff on macOS) must not read them.
func TestSavedLettersAreOwnerOnly(t *testing.T) {
	data := []byte("secret")
	m := msg(api.AttachmentRef{Name: "report.txt", SHA256: sum(data), Size: int64(len(data))})
	dir, files, err := Save(context.Background(), t.TempDir(), m, newDL(data).fn)
	require.NoError(t, err)
	for _, p := range []string{dir} {
		st, err := os.Stat(p)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o700), st.Mode().Perm(), p)
	}
	for _, p := range append(files, filepath.Join(dir, "message.md")) {
		st, err := os.Stat(p)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), st.Mode().Perm(), p)
	}
}
