package semver_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/semver"
)

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.2.1", "0.2.1", 0},
		{"0.2.1", "v0.2.1", 0},
		{"0.2.1", "0.2.2", -1},
		{"0.10.0", "0.9.9", 1},
		{"1.0.0", "0.99.99", 1},
		{"0.3.0-rc1", "0.3.0", -1},
		{"0.3.0", "0.3.0-rc1", 1},
		{"0.3.0-rc1", "0.3.0-rc2", -1},
		{"0.3.0-rc1", "0.2.9", 1},
	}
	for _, c := range cases {
		got, ok := semver.Compare(c.a, c.b)
		require.True(t, ok, "%s vs %s", c.a, c.b)
		require.Equal(t, c.want, got, "%s vs %s", c.a, c.b)
	}
}

func TestCompareRejectsNonVersions(t *testing.T) {
	for _, bad := range []string{"dev", "", "1.2", "1.2.3.4", "01.2.3", "1.2.x", "1.2.3-", "1.2.3-rc 1", "1.2.3\x1b[31m", "99999999999999999999.0.0", "1.2.3-" + strings.Repeat("a", 64)} {
		_, ok := semver.Compare(bad, "1.2.3")
		require.False(t, ok, "%q", bad)
		require.False(t, semver.Valid(bad), "%q", bad)
	}
	require.True(t, semver.Valid("v0.2.1"))
	require.True(t, semver.Valid("0.3.0-rc.1"))
}
