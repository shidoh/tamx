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
	var unread, awaiting, owed, all, open bool
	var limit int
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "List letter headers (of all accounts, newest first, unless --account)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := client.ListOptions{Folder: folder, Unread: unread, Awaiting: awaiting, Owed: owed, From: from, Limit: limit, All: all, Open: open}
			return listLetters(cmd, deps, opts, listSummary(opts))
		},
	}
	cmd.Flags().StringVar(&folder, "folder", "Inbox", "folder to list (Sent shows letters you sent)")
	cmd.Flags().BoolVar(&unread, "unread", false, "only unread letters")
	cmd.Flags().StringVar(&from, "from", "", "only letters from this sender")
	cmd.Flags().BoolVar(&awaiting, "awaiting", false, "only requests you sent that nobody has answered yet, whatever the folder")
	cmd.Flags().BoolVar(&owed, "owed", false, "only requests others sent you that nobody has answered yet, in every folder but Muted")
	cmd.Flags().BoolVar(&all, "all", false, "also show letters sent to your other endpoints")
	cmd.Flags().BoolVar(&open, "open", false, "leave out letters of closed threads")
	cmd.Flags().IntVar(&limit, "limit", defaultInboxLimit, "maximum letters to show")
	cmd.MarkFlagsMutuallyExclusive("awaiting", "owed")
	return cmd
}

// listSummary is the summary line of a listing before its counts: the folder or view, and for
// the awaiting and owed views the time the waiting is measured to.
func listSummary(opts client.ListOptions) mcpserver.Summary {
	sum := mcpserver.Summary{Folder: mcpserver.ListLabel(opts)}
	if opts.Awaiting || opts.Owed {
		sum.Now = time.Now()
	}
	return sum
}

// listLetters lists the letters opts selects, from every account unless --account, under sum
// (its counts filled in), each letter by its number. A person at a terminal gets
// aligned rows; the awaiting and owed views keep the agent format, which says how long each has waited.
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
		if mode := deps.outputMode(cmd); mode.Human && sum.Now.IsZero() {
			return mode.print(cmd, formatHumanInbox(hs, sum, failed, s.selfNames(ctx, listedAccounts(hs)), !s.set.Single(), time.Now(), deps.stdoutWidth(mode), mode.Styles))
		}
		return line(cmd, mcpserver.FormatInbox(hs, sum, failed, mcpserver.FormatHeaders))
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
	if mode := deps.outputMode(cmd); mode.Human && sum.Now.IsZero() {
		return mode.print(cmd, formatHumanInbox(hs, sum, nil, s.selfNames(ctx, []string{acc.Name}), !s.set.Single(), time.Now(), deps.stdoutWidth(mode), mode.Styles))
	}
	return line(cmd, mcpserver.FormatHeaders(hs, sum))
}

func newPendingCmd(deps Deps) *cobra.Command {
	return newWaitingCmd(deps, client.ListOptions{Awaiting: true}, &cobra.Command{
		Use:   "pending",
		Short: "List requests you sent that nobody has answered yet, and how long each has waited (inbox --awaiting)",
	})
}

func newOwedCmd(deps Deps) *cobra.Command {
	return newWaitingCmd(deps, client.ListOptions{Owed: true}, &cobra.Command{
		Use:   "owed",
		Short: "List requests others sent you that nobody has answered yet, and how long each has waited (inbox --owed)",
		Long: "List requests others sent you that nobody has answered yet, and how long each has waited, from\n" +
			"every folder but Muted. An answer by anyone but the requester, or closing the thread, removes a\n" +
			"request; reading or archiving it does not. Requests sent to another of your endpoints are\n" +
			"hidden: tamx inbox --owed --all shows them too.",
	})
}

// newWaitingCmd completes cmd, a command that lists the view of unanswered requests opts selects.
func newWaitingCmd(deps Deps, opts client.ListOptions, cmd *cobra.Command) *cobra.Command {
	var limit int
	cmd.Args = cobra.NoArgs
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		opts.Limit = limit
		return listLetters(cmd, deps, opts, listSummary(opts))
	}
	cmd.Flags().IntVar(&limit, "limit", defaultInboxLimit, "maximum letters to show")
	return cmd
}
