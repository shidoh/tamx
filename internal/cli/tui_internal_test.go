package cli

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/config"
)

func tuiSession(t *testing.T) session {
	t.Helper()
	cfg := config.Client{
		Machine: "laptop", InboxDir: "/inbox", DefaultAccount: "home",
		Accounts: []config.Account{
			{Name: "work", ServerURL: "http://work.invalid", Token: "t1", Team: "acme"},
			{Name: "home", ServerURL: "http://home.invalid", Token: "t2", Team: "fam"},
			{Name: "lab", ServerURL: "http://lab.invalid", Token: "t3"},
		},
	}
	set, err := accounts.New(cfg, nil, "cli.laptop")
	require.NoError(t, err)
	return session{set: set, cfg: cfg}
}

func names(t *testing.T, s session, chosen string) []string {
	t.Helper()
	accs, err := tuiAccounts(s, chosen)
	require.NoError(t, err)
	out := make([]string, len(accs))
	for i, a := range accs {
		require.NotNil(t, a.Mail)
		require.NotNil(t, a.Admin)
		out[i] = a.Name
	}
	return out
}

func TestTUIAccountsDefaultFirstThenConfigOrder(t *testing.T) {
	s := tuiSession(t)
	require.Equal(t, []string{"home", "work", "lab"}, names(t, s, ""))
	require.Equal(t, []string{"lab", "work", "home"}, names(t, s, "lab"))

	accs, err := tuiAccounts(s, "")
	require.NoError(t, err)
	require.Equal(t, "fam", accs[0].Team)
	require.Equal(t, filepath.Join("/inbox", "fam"), accs[0].InboxDir)
	require.Equal(t, filepath.Join("/inbox", "lab"), accs[2].InboxDir, "the account name stands in for an unknown team")
}

func TestTUIAccountsUnknownName(t *testing.T) {
	_, err := tuiAccounts(tuiSession(t), "nope")
	require.ErrorContains(t, err, `no account "nope"`)
}
