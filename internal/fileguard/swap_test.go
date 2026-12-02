package fileguard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Regression: the info CheckFile returns must identify the checked file, not whatever
// the path names later. On Windows os.Lstat leaves the file ID to be read by path on the
// first os.SameFile, so a file swapped in after the check looked like the checked one.
func TestCheckFileInfoSurvivesSwap(t *testing.T) {
	e := setup(t)
	g, err := New(e.repo, nil)
	require.NoError(t, err)
	checked := filepath.Join(e.repo, "docs", "report.md")
	other := filepath.Join(e.repo, "docs", "other.md")
	write(t, other, "swapped in")

	_, info, err := g.CheckFile(checked)
	require.NoError(t, err)
	require.NoError(t, os.Rename(other, checked))

	f, err := os.Open(checked)
	require.NoError(t, err)
	defer f.Close()
	opened, err := f.Stat()
	require.NoError(t, err)
	require.False(t, os.SameFile(info, opened), "a file swapped in after the check must not match it")
}
