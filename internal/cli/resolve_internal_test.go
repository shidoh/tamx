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

// Regression: the agent must never attach the client config (it holds tokens).
func TestGuardDeniesConfig(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	cfgPath := filepath.Join(home, ".config", "tamx", "config.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(cfgPath), 0o700))
	require.NoError(t, os.WriteFile(cfgPath, []byte("token"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(cfgPath), "notes.txt"), []byte("x"), 0o600))

	g, err := newGuard(home, []string{home}, cfgPath)
	require.NoError(t, err)
	_, err = g.Check(cfgPath)
	require.Error(t, err)
	_, err = g.Check(filepath.Join(filepath.Dir(cfgPath), "notes.txt"))
	require.Error(t, err)

	// A config kept directly in the repo root denies the file, not the whole repo.
	repoCfg := filepath.Join(home, "config.toml")
	require.NoError(t, os.WriteFile(repoCfg, []byte("token"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(home, "readme.md"), []byte("x"), 0o600))
	g, err = newGuard(home, nil, repoCfg)
	require.NoError(t, err)
	_, err = g.Check(repoCfg)
	require.Error(t, err)
	_, err = g.Check(filepath.Join(home, "readme.md"))
	require.NoError(t, err)
}
