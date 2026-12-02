package fileguard

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func write(t *testing.T, p, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
}

type env struct {
	base, repo, vault string
}

func setup(t *testing.T) env {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	repo := filepath.Join(base, "repo")
	vault := filepath.Join(base, "vault")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	write(t, filepath.Join(repo, ".git", "config"), "x")
	write(t, filepath.Join(repo, ".tamxignore"), "# comment\n\nsecret/\n*.dump\n")
	write(t, filepath.Join(repo, "docs", "report.md"), "r")
	write(t, filepath.Join(repo, "secret", "a.md"), "s")
	write(t, filepath.Join(repo, "db.dump"), "d")
	write(t, filepath.Join(repo, ".env.local"), "e")
	write(t, filepath.Join(repo, "keys", "id_ed25519"), "k")
	write(t, filepath.Join(repo, "cert.pem"), "c")
	write(t, filepath.Join(repo, "tls.key"), "c")
	write(t, filepath.Join(repo, ".ssh", "known_hosts"), "c")
	write(t, filepath.Join(repo, ".ssh", "id_rsa"), "c")
	write(t, filepath.Join(vault, "note.md"), "n")
	write(t, filepath.Join(vault, ".env"), "n")
	write(t, filepath.Join(vault, "secret", "b.md"), "n") // tamxignore does not apply outside repo
	write(t, filepath.Join(base, "outside.md"), "o")
	write(t, filepath.Join(base, "repo2", "x.md"), "o")
	return env{base, repo, vault}
}

func TestCheck(t *testing.T) {
	e := setup(t)
	link := filepath.Join(e.repo, "docs", "link.md")
	outside := filepath.Join(e.base, "outside.md") // absolute, outside every root, on every OS
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.NoError(t, os.Symlink(filepath.Join(e.repo, "docs", "report.md"), filepath.Join(e.repo, "docs", "inner.md")))
	require.NoError(t, os.Symlink(filepath.Join(e.repo, ".env.local"), filepath.Join(e.repo, "docs", "innocent.md")))

	t.Chdir(t.TempDir())
	g, err := New(e.repo, []string{e.vault})
	require.NoError(t, err)

	cases := []struct {
		name, path, reason string
	}{
		{"relative ok", "docs/report.md", ""},
		{"absolute in repo ok", filepath.Join(e.repo, "docs", "report.md"), ""},
		{"allowed dir ok", filepath.Join(e.vault, "note.md"), ""},
		{"absolute outside", outside, ReasonOutsideAllowed},
		{"ignored dir", "secret/a.md", ReasonTamxignore},
		{"ignored glob", "db.dump", ReasonTamxignore},
		{"env", ".env.local", ReasonBuiltin},
		{"id_ key", "keys/id_ed25519", ReasonBuiltin},
		{"pem", "cert.pem", ReasonBuiltin},
		{"key suffix", "tls.key", ReasonBuiltin},
		{"git dir", ".git/config", ReasonBuiltin},
		{"ssh dir", ".ssh/known_hosts", ReasonBuiltin},
		{"builtin in allowed dir", filepath.Join(e.vault, ".env"), ReasonBuiltin},
		{"tamxignore not applied outside repo", filepath.Join(e.vault, "secret", "b.md"), ""},
		{"symlink out of roots", "docs/link.md", ReasonOutsideAllowed},
		{"symlink inside ok", "docs/inner.md", ""},
		{"symlink to builtin", "docs/innocent.md", ReasonBuiltin},
		{"upper env", ".ENV.local", ReasonBuiltin},
		{"upper ssh", ".SSH/ID_RSA", ReasonBuiltin},
		{"upper pem", "cert.PEM", ReasonBuiltin},
		{"upper ignored dir", "SECRET/a.md", ReasonTamxignore},
		{"dotdot escape", "docs/../../outside.md", ReasonOutsideAllowed},
		{"prefix trick", filepath.Join(e.base, "repo2", "x.md"), ReasonOutsideAllowed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if strings.HasPrefix(c.name, "upper") {
				if _, err := os.Stat(filepath.Join(e.repo, c.path)); err != nil {
					t.Skip("case-sensitive filesystem: aliasing impossible")
				}
			}
			abs, err := g.Check(c.path)
			if c.reason == "" {
				require.NoError(t, err)
				require.True(t, filepath.IsAbs(abs))
				return
			}
			var de *DeniedError
			require.True(t, errors.As(err, &de), "got %v", err)
			require.Equal(t, c.reason, de.Reason)
			require.True(t, strings.HasSuffix(de.Error(), ": "+c.reason))
		})
	}

	t.Run("abs of relative is inside repo", func(t *testing.T) {
		abs, err := g.Check("docs/report.md")
		require.NoError(t, err)
		require.Equal(t, filepath.Join(e.repo, "docs", "report.md"), abs)
	})
	t.Run("missing file is plain error", func(t *testing.T) {
		_, err := g.Check("docs/nope.md")
		require.Error(t, err)
		var de *DeniedError
		require.False(t, errors.As(err, &de))
	})
}

func TestCheckNoRepo(t *testing.T) {
	e := setup(t)
	t.Chdir(e.vault)
	g, err := New("", []string{e.vault})
	require.NoError(t, err)

	abs, err := g.Check(filepath.Join(e.vault, "note.md"))
	require.NoError(t, err)
	require.Equal(t, filepath.Join(e.vault, "note.md"), abs)

	var de *DeniedError
	_, err = g.Check("note.md")
	require.True(t, errors.As(err, &de))
	require.Equal(t, ReasonOutsideAllowed, de.Reason)

	_, err = g.Check(filepath.Join(e.repo, "docs", "report.md"))
	require.True(t, errors.As(err, &de))
	require.Equal(t, ReasonOutsideAllowed, de.Reason)
}

func TestFindRepoRoot(t *testing.T) {
	e := setup(t)
	require.Equal(t, e.repo, FindRepoRoot(filepath.Join(e.repo, "docs")))
	require.Equal(t, e.repo, FindRepoRoot(e.repo))
	require.Equal(t, "", FindRepoRoot(e.vault))
}

func TestNewSkipsMissingAllowedDir(t *testing.T) {
	g, err := New("", []string{filepath.Join(t.TempDir(), "missing")})
	require.NoError(t, err)
	_, err = g.Check("/etc/hosts")
	require.Error(t, err)
}

func TestBuiltinDeniedSegments(t *testing.T) {
	for _, s := range []string{"cert.pem.", "cert.pem ", "cert.pem::$DATA", "CERT.PEM", ".Env", "ID_x", ".GIT"} {
		require.True(t, builtinDenied([]string{"a", s}), s)
	}
	for _, s := range []string{"report.md", "valid", "environment"} {
		require.False(t, builtinDenied([]string{"a", s}), s)
	}
}

func TestCheckDirectoryAndMissing(t *testing.T) {
	e := setup(t)
	g, err := New(e.repo, nil)
	require.NoError(t, err)
	var de *DeniedError

	_, err = g.Check("docs")
	require.Error(t, err)
	require.False(t, errors.As(err, &de))
	require.Contains(t, err.Error(), "not a regular file")

	// missing inside a root: plain error; missing outside: indistinguishable deny
	_, err = g.Check("docs/nope.md")
	require.Error(t, err)
	require.False(t, errors.As(err, &de))
	_, err = g.Check(filepath.Join(e.base, "nonexistent-tamx-dir", "x"))
	require.True(t, errors.As(err, &de))
	require.Equal(t, ReasonOutsideAllowed, de.Reason)
}
