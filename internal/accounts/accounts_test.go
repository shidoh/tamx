package accounts_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/config"
)

func set(t *testing.T, accs ...config.Account) *accounts.Set {
	t.Helper()
	s, err := accounts.New(config.Client{DefaultAccount: accs[0].Name, Accounts: accs}, nil, "cli.laptop")
	require.NoError(t, err)
	return s
}

func TestForRecipients(t *testing.T) {
	s := set(t,
		config.Account{Name: "work", ServerURL: "http://w", Team: "corp"},
		config.Account{Name: "home", ServerURL: "http://h", Team: "fam"},
	)
	for to, want := range map[string]string{"ivan@fam": "home", "ivan@corp": "work", "ivan": "work", "ivan+hermes.home@fam": "home"} {
		_, acc, err := s.ForRecipients([]string{to}, "")
		require.NoError(t, err, to)
		require.Equal(t, want, acc.Name, to)
	}
	_, acc, err := s.ForRecipients([]string{"ivan", "petr@fam"}, "")
	require.NoError(t, err)
	require.Equal(t, "home", acc.Name, "bare names go through the account of the named team")

	_, _, err = s.ForRecipients([]string{"ivan@corp", "petr@fam"}, "")
	require.EqualError(t, err, "recipients belong to different teams (corp, fam); send separate letters")
	_, _, err = s.ForRecipients([]string{"ivan@zzz"}, "")
	require.EqualError(t, err, "no account for team zzz")

	_, acc, err = s.ForRecipients([]string{"ivan"}, "home")
	require.NoError(t, err)
	require.Equal(t, "home", acc.Name)
	_, _, err = s.ForRecipients([]string{"ivan@corp"}, "home")
	require.ErrorContains(t, err, "team corp")
	_, _, err = s.ForRecipients([]string{"ivan"}, "nope")
	require.ErrorContains(t, err, `no account "nope"`)
}

func TestForNameAndRef(t *testing.T) {
	s := set(t,
		config.Account{Name: "work", ServerURL: "http://w", Team: "corp"},
		config.Account{Name: "home", ServerURL: "http://h", Team: "fam"},
	)
	_, acc, err := s.ForName("")
	require.NoError(t, err)
	require.Equal(t, "work", acc.Name)

	_, acc, id, err := s.ForRef("fam#3", "")
	require.NoError(t, err)
	require.Equal(t, "home", acc.Name)
	require.EqualValues(t, 3, id)
	_, _, _, err = s.ForRef("3", "")
	require.ErrorContains(t, err, "<team>#<id>", "bare id is ambiguous with two accounts")
	_, acc, _, err = s.ForRef("3", "home")
	require.NoError(t, err, "an explicit account makes a bare id unambiguous")
	require.Equal(t, "home", acc.Name)
	_, _, _, err = s.ForRef("zzz#3", "")
	require.EqualError(t, err, "no account for team zzz")

	single := set(t, config.Account{Name: "default", ServerURL: "http://w", Team: "corp"})
	_, acc, id, err = single.ForRef("12", "")
	require.NoError(t, err)
	require.Equal(t, "default", acc.Name)
	require.EqualValues(t, 12, id)
}

func TestFillTeamsFromMe(t *testing.T) {
	var endpoint string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		endpoint = r.Header.Get("X-Tamx-Endpoint")
		_, _ = w.Write([]byte(`{"name":"me","team":"corp"}`))
	}))
	t.Cleanup(srv.Close)
	s := set(t, config.Account{Name: "default", ServerURL: srv.URL})
	require.Empty(t, s.All()[0].Account.Team)

	errs := s.FillTeams(context.Background())
	require.Empty(t, errs)
	require.Equal(t, "corp", s.All()[0].Account.Team)
	require.Equal(t, "cli.laptop", endpoint)
	_, acc, err := s.ForRecipients([]string{"ivan@corp"}, "")
	require.NoError(t, err)
	require.Equal(t, "default", acc.Name)
}

func TestFillTeamsRejectsBadTeam(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"name":"me","team":"../etc"}`))
	}))
	t.Cleanup(srv.Close)
	s := set(t, config.Account{Name: "default", ServerURL: srv.URL})
	errs := s.FillTeams(context.Background())
	require.ErrorContains(t, errs["default"], "bad_name")
	require.Empty(t, s.All()[0].Account.Team, "a team unsafe as a directory name is not taken")
}
