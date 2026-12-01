//go:build unix

package fileguard

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression: a hard link inside the repo can point at a file outside it.
func TestHardLinkDenied(t *testing.T) {
	e := setup(t)
	outside := filepath.Join(e.base, "outside.txt")
	write(t, outside, "private")
	link := filepath.Join(e.repo, "docs", "hl.txt")
	require.NoError(t, os.Link(outside, link))
	g, err := New(e.repo, nil)
	require.NoError(t, err)

	_, err = g.Check(link)
	var denied *DeniedError
	require.True(t, errors.As(err, &denied), "got %v", err)
	require.Equal(t, ReasonBuiltin, denied.Reason)

	_, err = g.Check(filepath.Join(e.repo, "docs", "report.md"))
	require.NoError(t, err)
}

func TestCheckFileReturnsInfoOfCheckedFile(t *testing.T) {
	e := setup(t)
	g, err := New(e.repo, nil)
	require.NoError(t, err)
	p, info, err := g.CheckFile(filepath.Join(e.repo, "docs", "report.md"))
	require.NoError(t, err)
	st, err := os.Stat(p)
	require.NoError(t, err)
	require.True(t, os.SameFile(info, st))
}
