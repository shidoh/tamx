package accounts_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/config"
)

// Mixed teams are reported as such even when an account is named.
func TestForRecipientsMixedTeamsWithAccount(t *testing.T) {
	s := set(t,
		config.Account{Name: "work", ServerURL: "http://w", Team: "corp"},
		config.Account{Name: "home", ServerURL: "http://h", Team: "fam"},
	)
	_, _, err := s.ForRecipients([]string{"ivan@corp", "petr@fam"}, "home")
	require.EqualError(t, err, "recipients belong to different teams (corp, fam); send separate letters")
}
