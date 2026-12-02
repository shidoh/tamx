package model

import (
	"errors"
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
	require.ErrorIs(t, err, ErrAmbiguousRef)

	for _, bad := range []string{"corp#", "corp#x", "corp#0", "corp#-1", "Bad Team#1", "", "x"} {
		_, err := ParseMessageRef(bad, "corp")
		require.Error(t, err, bad)
	}
}

func TestParseMessageSelector(t *testing.T) {
	for in, want := range map[string]MessageSelector{
		"5":           {Team: "corp", From: 5, To: 5},
		"corp#5":      {Team: "corp", From: 5, To: 5},
		"4-8":         {Team: "corp", From: 4, To: 8, Range: true},
		"corp#4-8":    {Team: "corp", From: 4, To: 8, Range: true},
		"my-team#4-8": {Team: "my-team", From: 4, To: 8, Range: true},
		"7-7":         {Team: "corp", From: 7, To: 7, Range: true},
	} {
		got, err := ParseMessageSelector(in, "corp")
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, bad := range []string{"8-4", "0-3", "4-", "-4", "a-b", "4-8-9", "corp#", ""} {
		_, err := ParseMessageSelector(bad, "corp")
		require.Error(t, err, bad)
	}
	_, err := ParseMessageSelector("4-8", "")
	require.ErrorContains(t, err, "<team>#<id>", "a bare range is ambiguous with several accounts")
	require.ErrorIs(t, err, ErrAmbiguousRef)
	_, err = ParseMessageSelector("a-8", "")
	require.False(t, errors.Is(err, ErrAmbiguousRef), "a malformed range is a bad range, not an ambiguous number")
}
