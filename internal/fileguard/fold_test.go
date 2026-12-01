package fileguard

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// aliasResolves reports whether the filesystem opens alias as the existing file
// (true on case- and normalization-insensitive filesystems such as APFS).
func aliasResolves(repo, alias string) bool {
	_, err := os.Stat(filepath.Join(repo, alias))
	return err == nil
}

func requireDenied(t *testing.T, g *Guard, p, reason string) {
	t.Helper()
	_, err := g.Check(p)
	var de *DeniedError
	require.True(t, errors.As(err, &de), "%q: got %v", p, err)
	require.Equal(t, reason, de.Reason, p)
}

// Regression: Unicode aliases (long s, ligatures, NFD) that a case-insensitive
// filesystem resolves to a denied file must be denied too.
func TestCheckUnicodeAliases(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	repo := filepath.Join(base, "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	write(t, filepath.Join(repo, ".tamxignore"), "secrets/\ncafé.txt\nconfig/\n")
	write(t, filepath.Join(repo, "secrets", "db.txt"), "S")
	write(t, filepath.Join(repo, "café.txt"), "C")
	write(t, filepath.Join(repo, "config", "prod.txt"), "P")
	write(t, filepath.Join(repo, ".ssh", "id"), "K")
	write(t, filepath.Join(repo, "docs", "ok.md"), "ok")
	g, err := New(repo, nil)
	require.NoError(t, err)

	cases := []struct{ path, reason string }{
		{"ſecrets/db.txt", ReasonTamxignore},
		{"SECRETS/db.txt", ReasonTamxignore},
		{"conﬁg/prod.txt", ReasonTamxignore},
		{"café.txt", ReasonTamxignore},
		{".ſsh/id", ReasonBuiltin},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			if !aliasResolves(repo, c.path) {
				t.Skip("filesystem does not resolve this alias")
			}
			requireDenied(t, g, c.path, c.reason)
		})
	}

	t.Run("canonical spelling returned", func(t *testing.T) {
		if !aliasResolves(repo, "DOCS/OK.md") {
			t.Skip("case-sensitive filesystem")
		}
		got, err := g.Check("DOCS/OK.md")
		require.NoError(t, err)
		require.Equal(t, filepath.Join(repo, "docs", "ok.md"), got)
	})
}

// FS-independent: canonicalSegs maps aliases to on-disk names and denies unknown ones.
func TestCanonicalSegs(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "secrets", "db.txt"), "S")
	write(t, filepath.Join(root, "café.txt"), "C")

	segs, ok := canonicalSegs(root, []string{"ſecrets", "DB.txt"})
	require.True(t, ok)
	require.Equal(t, []string{"secrets", "db.txt"}, segs)

	segs, ok = canonicalSegs(root, []string{"café.txt"})
	require.True(t, ok)
	require.Equal(t, []string{"café.txt"}, segs)

	_, ok = canonicalSegs(root, []string{"nothere"})
	require.False(t, ok)
}

func TestIgnoredFolded(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".tamxignore"), "Secrets/\nconﬁg/\n")
	m, err := loadIgnore(root)
	require.NoError(t, err)
	g := &Guard{matcher: m}
	require.True(t, g.ignored([]string{"ſecrets", "a"}))
	require.True(t, g.ignored([]string{"config", "a"}))
	require.False(t, g.ignored([]string{"docs", "a"}))
}
