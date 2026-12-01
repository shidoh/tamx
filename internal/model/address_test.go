package model_test

import (
	"strings"
	"testing"

	"github.com/shidoh/tamx/internal/model"
	"github.com/stretchr/testify/require"
)

func TestParseAddress(t *testing.T) {
	a, err := model.ParseAddress("ivan", "corp")
	require.NoError(t, err)
	require.Equal(t, model.Address{Name: "ivan", Team: "corp"}, a)

	a, err = model.ParseAddress("backend@corp", "corp")
	require.NoError(t, err)
	require.Equal(t, "backend", a.Name)

	_, err = model.ParseAddress("ivan@other", "corp")
	require.ErrorIs(t, err, model.ErrUnknownTeam)

	for _, bad := range []string{"", "Ivan", "-x", "a b", strings.Repeat("a", 33)} {
		_, err = model.ParseAddress(bad, "corp")
		require.ErrorIs(t, err, model.ErrBadName, bad)
	}
}

func TestValidateName(t *testing.T) {
	require.NoError(t, model.ValidateName("a.b_c-1"))
	require.NoError(t, model.ValidateName(strings.Repeat("a", 32)))
	require.ErrorIs(t, model.ValidateName("a@b"), model.ErrBadName)
}

func TestAddressString(t *testing.T) {
	require.Equal(t, "ivan@corp", model.Address{Name: "ivan", Team: "corp"}.String())
}
