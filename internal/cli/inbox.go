package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
)

const (
	defaultInboxLimit = 20
	maxInboxLimit     = 200 // the server's page size
)

func newInboxCmd(deps Deps) *cobra.Command {
	var folder, from string
	var unread, awaiting, all bool
	var limit int
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "List letter headers (of all accounts, newest first, unless --account)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if limit < 1 || limit > maxInboxLimit {
				return fmt.Errorf("--limit must be 1..%d", maxInboxLimit)
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			ctx, cancel := call(cmd)
			defer cancel()
			opts := client.ListOptions{Folder: folder, Unread: unread, Awaiting: awaiting, From: from, Limit: limit, All: all}
			if account(cmd) == "" && !s.set.Single() {
				hs, totals, failed, err := s.set.List(ctx, opts)
				if err != nil {
					return err
				}
				sum := mcpserver.Summary{Folder: mcpserver.ListLabel(folder, awaiting), Total: totals.Total, Unread: totals.Unread}
				return showList(cmd, s, folder, mcpserver.FormatInbox(hs, sum, failed, mcpserver.FormatNumbered), hs)
			}
			c, acc, err := s.set.ForName(account(cmd))
			if err != nil {
				return err
			}
			list, err := c.List(ctx, opts)
			if err != nil {
				return err
			}
			sum := mcpserver.Summary{Folder: mcpserver.ListLabel(folder, awaiting), Total: list.Total, Unread: list.Unread}
			hs := accounts.Tag(acc, list.Messages)
			return showList(cmd, s, folder, mcpserver.FormatNumbered(hs, sum), hs)
		},
	}
	cmd.Flags().StringVar(&folder, "folder", "Inbox", "folder to list (Sent shows letters you sent)")
	cmd.Flags().BoolVar(&unread, "unread", false, "only unread letters")
	cmd.Flags().StringVar(&from, "from", "", "only letters from this sender")
	cmd.Flags().BoolVar(&awaiting, "awaiting", false, "only requests that have no answer yet")
	cmd.Flags().BoolVar(&all, "all", false, "also show letters sent to your other endpoints")
	cmd.Flags().IntVar(&limit, "limit", defaultInboxLimit, "maximum letters to show")
	return cmd
}

// showList prints a listing and remembers it, so that commands can take its positions. An empty
// listing numbers nothing, so the list shown before keeps its numbers.
func showList(cmd *cobra.Command, s session, folder, text string, hs []accounts.Header) error {
	if s.listErr != nil {
		return s.listErr
	}
	if err := line(cmd, text); err != nil {
		return err
	}
	if len(hs) == 0 {
		return nil
	}
	return saveList(s.listPath, newWorkList(folder, hs))
}
