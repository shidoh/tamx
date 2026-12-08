package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
)

func newCloseCmd(deps Deps) *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "close NUMBER|TEAM#NUMBER",
		Short: "Close the thread of a letter for everyone in it: the matter is settled",
		Long: "Close the thread of a letter for everyone in it, so they and their agents leave it alone; " +
			"lists mark its letters [closed], pending drops its requests, and reading one says who closed it. " +
			"A new letter in the thread opens it again; " + refHelp + ".",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeThread(cmd, deps, args[0], func(ctx context.Context, c *client.Client, id int64) error {
				return c.CloseThread(ctx, id, note)
			}, reported("Closed thread %s."))
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "why it is closed, shown to everyone in the thread")
	return cmd
}

func newReopenCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "reopen NUMBER|TEAM#NUMBER",
		Short: "Open a closed thread again",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeThread(cmd, deps, args[0], func(ctx context.Context, c *client.Client, id int64) error {
				return c.ReopenThread(ctx, id)
			}, reported("Reopened thread %s."))
		},
	}
}

func newTakeCmd(deps Deps) *cobra.Command {
	var note string
	var force bool
	cmd := &cobra.Command{
		Use:   "take NUMBER|TEAM#NUMBER",
		Short: "Take the thread of a letter: tell everyone in it you are working on it",
		Long: "Take the thread of a letter, so everyone in it and their agents see you are on it " +
			"(lists mark it [taken: you]). A thread someone else took is refused unless --force, which " +
			"takes it over. Drop it when you stop; closing the thread releases it too; " + refHelp + ".",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var claim api.Claim
			return changeThread(cmd, deps, args[0], func(ctx context.Context, c *client.Client, id int64) error {
				var err error
				claim, err = c.TakeThread(ctx, id, note, force)
				return err
			}, func(team string, id int64) string { return mcpserver.FormatTaken(team, id, claim) })
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "what you are doing, shown to everyone in the thread")
	cmd.Flags().BoolVar(&force, "force", false, "take it over from whoever holds it")
	return cmd
}

func newDropCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "drop NUMBER|TEAM#NUMBER",
		Short: "Release a thread you took",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeThread(cmd, deps, args[0], func(ctx context.Context, c *client.Client, id int64) error {
				return c.DropThread(ctx, id)
			}, reported("Dropped thread %s."))
		},
	}
}

// reported reports a thread change as format with the letter number.
func reported(format string) func(string, int64) string {
	return func(team string, id int64) string { return fmt.Sprintf(format, mcpserver.Ref(team, id)) }
}

// changeThread applies change to the thread of the letter ref and prints report(team, id).
func changeThread(cmd *cobra.Command, deps Deps, ref string, change func(context.Context, *client.Client, int64) error,
	report func(team string, id int64) string) error {
	s, err := deps.open(clientTag)
	if err != nil {
		return err
	}
	s.fillTeams(cmd)
	c, acc, id, err := s.letter(cmd, ref, account(cmd))
	if err != nil {
		return err
	}
	ctx, cancel := call(cmd)
	defer cancel()
	if err := change(ctx, c, id); err != nil {
		return err
	}
	return line(cmd, report(acc.Team, id))
}
