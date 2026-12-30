package cli

import (
	"context"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/tui"
)

var (
	_ tui.Mailbox = (*client.Client)(nil)
	_ tui.Admin   = (*client.Client)(nil)
)

const (
	// minPoll keeps a forgotten TUI from hammering the server.
	minPoll = 5 * time.Second
	// tuiStartupTimeout bounds team learning before the screen opens: an unreachable server
	// must not keep the TUI from starting.
	tuiStartupTimeout = 5 * time.Second
)

func newTUICmd(deps Deps) *cobra.Command {
	var poll time.Duration
	cmd := &cobra.Command{
		Use:   "tui",
		Short: "Read and write letters in a full-screen terminal UI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if poll < minPoll {
				return errors.New("--poll must be at least 5s")
			}
			if !deps.stdinIsTerminal() {
				return errors.New("tamx tui needs a terminal")
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			learnTeamsWithin(cmd.Context(), s, tuiStartupTimeout)
			accs, err := tuiAccounts(s, account(cmd))
			if err != nil {
				return err
			}
			// Without a home folder there is no place for drafts; the TUI then says so when it matters.
			drafts, _ := config.DraftsDir()
			return tui.Run(cmd.Context(), tui.Options{Accounts: accs, Poll: poll, Getenv: deps.getenv(), DraftDir: drafts})
		},
	}
	cmd.Flags().DurationVar(&poll, "poll", tui.DefaultPoll, "how often to reload the view (at least 5s); with a 0.6.0 server new letters show at once and the view is reloaded once a minute")
	return cmd
}

// learnTeamsWithin asks the servers of team-less accounts for their teams, giving up after d;
// a failure shows up later in the TUI's own calls, as with fillTeams.
func learnTeamsWithin(ctx context.Context, s session, d time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	s.set.FillTeams(ctx)
}

// tuiAccounts lists the usable accounts in config order with the chosen one (default: the
// default account) first; an account refused for this run is left out.
func tuiAccounts(s session, chosen string) ([]tui.Account, error) {
	c, first, err := s.set.ForName(chosen)
	if err != nil {
		return nil, err
	}
	out := []tui.Account{tuiAccount(s.cfg.InboxDir, first, c)}
	for _, e := range s.set.All() {
		if e.Account.Name == first.Name {
			continue
		}
		c, acc, err := s.set.ForName(e.Account.Name)
		if err != nil {
			continue
		}
		out = append(out, tuiAccount(s.cfg.InboxDir, acc, c))
	}
	return out, nil
}

func tuiAccount(inboxBase string, acc config.Account, c *client.Client) tui.Account {
	return tui.Account{Name: acc.Name, Team: acc.Team, Server: acc.ServerURL,
		InboxDir: accounts.InboxDir(inboxBase, acc), Mail: c, Admin: c}
}
