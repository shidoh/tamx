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

func TestParseAddressEndpoint(t *testing.T) {
	a, err := model.ParseAddress("sam+hermes.home@corp", "corp")
	require.NoError(t, err)
	require.Equal(t, model.Address{Name: "sam", Endpoint: "hermes.home", Team: "corp"}, a)
	require.Equal(t, "sam+hermes.home", a.Local())
	require.Equal(t, "sam+hermes.home@corp", a.String())

	a, err = model.ParseAddress("sam+cli.laptop", "corp")
	require.NoError(t, err)
	require.Equal(t, "cli.laptop", a.Endpoint)
	require.Equal(t, "sam", model.Address{Name: "sam", Team: "corp"}.Local())

	for _, bad := range []string{"a+b", "a+.x", "a+X.Y", "a+", "a+b.c.d", "a+b.", "a+" + strings.Repeat("x", 33) + ".y"} {
		_, err = model.ParseAddress(bad, "corp")
		require.ErrorIs(t, err, model.ErrBadEndpoint, bad)
	}
	_, err = model.ParseAddress("A+b.c", "corp")
	require.ErrorIs(t, err, model.ErrBadName)
	_, err = model.ParseAddress("a+b.c@other", "corp")
	require.ErrorIs(t, err, model.ErrUnknownTeam)
}

func TestValidateEndpoint(t *testing.T) {
	require.NoError(t, model.ValidateEndpoint("claude-code.laptop"))
	require.NoError(t, model.ValidateEndpoint(strings.Repeat("a", 32)+"."+strings.Repeat("b", 32)))
	for _, bad := range []string{"", "a", "a.", ".a", "A.b", "a_b.c", "a.b.c", "a b.c"} {
		require.ErrorIs(t, model.ValidateEndpoint(bad), model.ErrBadEndpoint, bad)
	}
}

func TestEndpointName(t *testing.T) {
	for _, tc := range []struct{ client, machine, want string }{
		{"cli", "laptop", "cli.laptop"},
		{"Claude Code", "MacBook_Pro", "claude-code.macbook-pro"},
		{"hermes", "home.local", "hermes.home-local"},
	} {
		got, err := model.EndpointName(tc.client, tc.machine)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
	for _, bad := range [][2]string{{"", "m"}, {"c", ""}, {strings.Repeat("c", 33), "m"}} {
		_, err := model.EndpointName(bad[0], bad[1])
		require.ErrorIs(t, err, model.ErrBadEndpoint, bad)
	}
}
