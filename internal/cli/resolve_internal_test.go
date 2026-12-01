package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveRepo(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, ".git"), 0o700))
	sub := filepath.Join(root, "a", "b")
	require.NoError(t, os.MkdirAll(sub, 0o700))

	require.Equal(t, "/explicit", resolveRepo("/explicit", sub))
	require.Equal(t, root, resolveRepo("", sub))
	require.Equal(t, "", resolveRepo("", t.TempDir()))
}
