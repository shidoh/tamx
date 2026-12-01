package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseMessageRef(t *testing.T) {
	r, err := ParseMessageRef("corp#12", "")
	require.NoError(t, err)
	require.Equal(t, MessageRef{Team: "corp", ID: 12}, r)
	require.Equal(t, "corp#12", r.String())

	r, err = ParseMessageRef("12", "corp")
	require.NoError(t, err)
	require.Equal(t, MessageRef{Team: "corp", ID: 12}, r)

	r, err = ParseMessageRef("#7", "fam")
	require.NoError(t, err)
	require.Equal(t, MessageRef{Team: "fam", ID: 7}, r)

	_, err = ParseMessageRef("12", "")
	require.ErrorContains(t, err, "<team>#<id>")

	for _, bad := range []string{"corp#", "corp#x", "corp#0", "corp#-1", "Bad Team#1", "", "x"} {
		_, err := ParseMessageRef(bad, "corp")
		require.Error(t, err, bad)
	}
}
