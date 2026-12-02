package accounts_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/config"
)

func TestGroupSelectors(t *testing.T) {
	s := set(t,
		config.Account{Name: "work", ServerURL: "http://w", Team: "corp"},
		config.Account{Name: "home", ServerURL: "http://h", Team: "fam"},
	)
	_, err := s.GroupSelectors([]string{"4-8"}, "")
	require.ErrorContains(t, err, "<team>#<id>", "a bare range is ambiguous with two accounts")

	sels, err := s.GroupSelectors([]string{"corp#4-8", "fam#2", "corp#12"}, "")
	require.NoError(t, err)
	require.Len(t, sels, 2)
	require.Equal(t, "work", sels[0].Account.Name)
	require.Equal(t, []int64{12}, sels[0].IDs)
	require.Equal(t, []api.IDRange{{From: 4, To: 8}}, sels[0].Ranges)
	require.Equal(t, "home", sels[1].Account.Name)
	require.Equal(t, []int64{2}, sels[1].IDs)

	sels, err = s.GroupSelectors([]string{"4-8"}, "home")
	require.NoError(t, err)
	require.Equal(t, "home", sels[0].Account.Name)
}
