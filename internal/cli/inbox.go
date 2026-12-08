package cli

import (
	"fmt"
	"time"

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
	var unread, awaiting, all, open bool
	var limit int
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "List letter headers (of all accounts, newest first, unless --account)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := client.ListOptions{Folder: folder, Unread: unread, Awaiting: awaiting, From: from, Limit: limit, All: all, Open: open}
			return listLetters(cmd, deps, opts, listSummary(folder, awaiting))
		},
	}
	cmd.Flags().StringVar(&folder, "folder", "Inbox", "folder to list (Sent shows letters you sent)")
	cmd.Flags().BoolVar(&unread, "unread", false, "only unread letters")
	cmd.Flags().StringVar(&from, "from", "", "only letters from this sender")
	cmd.Flags().BoolVar(&awaiting, "awaiting", false, "only requests that have no answer yet")
	cmd.Flags().BoolVar(&all, "all", false, "also show letters sent to your other endpoints")
	cmd.Flags().BoolVar(&open, "open", false, "leave out letters of closed threads")
	cmd.Flags().IntVar(&limit, "limit", defaultInboxLimit, "maximum letters to show")
	return cmd
}

// listSummary is the summary line of a listing before its counts: the folder or view, and for
// the awaiting view the time the waiting is measured to.
func listSummary(folder string, awaiting bool) mcpserver.Summary {
	sum := mcpserver.Summary{Folder: mcpserver.ListLabel(folder, awaiting)}
	if awaiting {
		sum.Now = time.Now()
	}
	return sum
}

// listLetters lists the letters opts selects, from every account unless --account, under sum
// (its counts filled in), and remembers the listing for positions. A person at a terminal gets
// aligned rows; the awaiting view keeps the agent format, which says how long each has waited.
func listLetters(cmd *cobra.Command, deps Deps, opts client.ListOptions, sum mcpserver.Summary) error {
	if opts.Limit < 1 || opts.Limit > maxInboxLimit {
		return fmt.Errorf("--limit must be 1..%d", maxInboxLimit)
	}
	s, err := deps.open(clientTag)
	if err != nil {
		return err
	}
	s.fillTeams(cmd)
	ctx, cancel := call(cmd)
	defer cancel()
	if account(cmd) == "" && !s.set.Single() {
		hs, totals, failed, err := s.set.List(ctx, opts)
		if err != nil {
			return err
		}
		sum.Total, sum.Unread = totals.Total, totals.Unread
		if mode := deps.outputMode(cmd); mode.Human && !opts.Awaiting {
			return showHumanList(cmd, s, mode, opts.Folder, formatHumanInbox(hs, sum, failed, s.selfNames(ctx, listedAccounts(hs)), time.Now(), deps.stdoutWidth(mode), mode.Styles), hs)
		}
		return showList(cmd, s, opts.Folder, mcpserver.FormatInbox(hs, sum, failed, mcpserver.FormatNumbered), hs)
	}
	c, acc, err := s.set.ForName(account(cmd))
	if err != nil {
		return err
	}
	list, err := c.List(ctx, opts)
	if err != nil {
		return err
	}
	sum.Total, sum.Unread = list.Total, list.Unread
	hs := accounts.Tag(acc, list.Messages)
	if mode := deps.outputMode(cmd); mode.Human && !opts.Awaiting {
		return showHumanList(cmd, s, mode, opts.Folder, formatHumanInbox(hs, sum, nil, s.selfNames(ctx, []string{acc.Name}), time.Now(), deps.stdoutWidth(mode), mode.Styles), hs)
	}
	return showList(cmd, s, opts.Folder, mcpserver.FormatNumbered(hs, sum), hs)
}

func newPendingCmd(deps Deps) *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "pending",
		Short: "List your requests nobody has answered yet, and how long each has waited (inbox --awaiting)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := client.ListOptions{Awaiting: true, Limit: limit}
			return listLetters(cmd, deps, opts, listSummary("", true))
		},
	}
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
