package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func newCloseCmd(deps Deps) *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "close POSITION|TEAM#ID",
		Short: "Close the thread of a letter for everyone in it: the matter is settled",
		Long: "Close the thread of a letter for everyone in it, so they and their agents leave it alone; " +
			"lists mark its letters [closed], pending drops its requests, and reading one says who closed it. " +
			"A new letter in the thread opens it again; " + refHelp + ".",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeThread(cmd, deps, args[0], "Closed thread %s.", func(ctx context.Context, c *client.Client, id int64) error {
				return c.CloseThread(ctx, id, note)
			})
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "why it is closed, shown to everyone in the thread")
	return cmd
}

func newReopenCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "reopen POSITION|TEAM#ID",
		Short: "Open a closed thread again",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeThread(cmd, deps, args[0], "Reopened thread %s.", func(ctx context.Context, c *client.Client, id int64) error {
				return c.ReopenThread(ctx, id)
			})
		},
	}
}

// changeThread applies change to the thread of the letter ref and reports done (one %s: the letter number).
func changeThread(cmd *cobra.Command, deps Deps, ref, done string, change func(context.Context, *client.Client, int64) error) error {
	s, err := deps.open(clientTag)
	if err != nil {
		return err
	}
	s.fillTeams(cmd)
	c, acc, id, err := s.letter(ref, account(cmd))
	if err != nil {
		return err
	}
	ctx, cancel := call(cmd)
	defer cancel()
	if err := change(ctx, c, id); err != nil {
		return err
	}
	return line(cmd, fmt.Sprintf(done, mcpserver.Ref(acc.Team, id)))
}
