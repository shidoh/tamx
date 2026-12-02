package fileguard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression: a .git in $HOME must not turn the whole home directory into the repo root.
func TestFindRepoRootStopsAtHome(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir reads it on Windows
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".git"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(home, "work", "notarepo"), 0o755))
	require.Equal(t, "", FindRepoRoot(filepath.Join(home, "work", "notarepo")))
	require.Equal(t, "", FindRepoRoot(home))

	require.NoError(t, os.MkdirAll(filepath.Join(home, "work", "proj", ".git"), 0o755))
	require.Equal(t, filepath.Join(home, "work", "proj"), FindRepoRoot(filepath.Join(home, "work", "proj")))
}

func TestBuiltinDeniesCredentialStores(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	files := []string{
		".aws/credentials", ".kube/config", ".docker/config.json", ".gnupg/pubring.kbx",
		".netrc", ".git-credentials", ".npmrc", ".pypirc", ".zsh_history", ".bash_history",
		"proj/terraform.tfstate", "proj/terraform.tfstate.backup", "proj/cert.p12",
		"proj/cert.pfx", "proj/store.jks", "proj/app.keystore", "keys/id_ed25519",
	}
	for _, f := range files {
		write(t, filepath.Join(root, f), "x")
	}
	write(t, filepath.Join(root, "docs", "history.md"), "ok")
	g, err := New(root, nil)
	require.NoError(t, err)
	for _, f := range files {
		requireDenied(t, g, f, ReasonBuiltin)
	}
	_, err = g.Check("docs/history.md")
	require.NoError(t, err)
}

func TestExtraDenyPaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	cfg := filepath.Join(root, ".config", "tamx", "config.toml")
	write(t, cfg, "token")
	write(t, filepath.Join(root, ".config", "tamx", "other.txt"), "x")
	write(t, filepath.Join(root, ".config", "other", "x.txt"), "x")
	g, err := New(root, nil, cfg, filepath.Dir(cfg))
	require.NoError(t, err)
	requireDenied(t, g, ".config/tamx/config.toml", ReasonBuiltin)
	requireDenied(t, g, ".config/tamx/other.txt", ReasonBuiltin)
	_, err = g.Check(".config/other/x.txt")
	require.NoError(t, err)
	if aliasResolves(root, ".CONFIG/TAMX/config.toml") {
		requireDenied(t, g, ".CONFIG/TAMX/config.toml", ReasonBuiltin)
	}
}
