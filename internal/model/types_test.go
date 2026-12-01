package model_test

import (
	"strings"
	"testing"

	"github.com/shidoh/tamx/internal/model"
	"github.com/stretchr/testify/require"
)

func TestValidateFolder(t *testing.T) {
	for _, ok := range []string{"Inbox", "Archive", "corp/billing", "релизы", "от backend"} {
		require.NoError(t, model.ValidateFolder(ok), ok)
	}
	require.ErrorIs(t, model.ValidateFolder("Sent"), model.ErrReservedFolder)
	for _, bad := range []string{"", "a//b", "/a", "a/", "a\\b", strings.Repeat("x", 101)} {
		require.Error(t, model.ValidateFolder(bad), bad)
	}
}

func TestKindValid(t *testing.T) {
	require.True(t, model.KindRequest.Valid())
	require.True(t, model.KindInfo.Valid())
	require.False(t, model.Kind("spam").Valid())
	require.False(t, model.Kind("").Valid())
}
