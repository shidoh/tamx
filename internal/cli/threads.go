package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/human"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/model"
)

const (
	defaultThreadsLimit = 20
	// defaultWidth is the width of a listing when the terminal does not tell its own.
	defaultWidth = 120
)

func newThreadsCmd(deps Deps) *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "threads",
		Short: "List conversations, the most recently active first; tamx thread N shows one",
		Long: "List conversations, received and sent, the most recently active first: the subject, the letters " +
			"and unread ones, request or info, open, closed or taken, and who wrote last to whom. " +
			"tamx thread N shows the letters of thread N. Built from your newest 200 letters.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if limit < 1 || limit > maxInboxLimit {
				return fmt.Errorf("--limit must be 1..%d", maxInboxLimit)
			}
			return listThreads(cmd, deps, limit)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", defaultThreadsLimit, "maximum threads to show")
	return cmd
}

// listThreads prints the threads of every account (or of --account) and remembers the newest
// letter of each, so that tamx thread N opens thread N.
func listThreads(cmd *cobra.Command, deps Deps, limit int) error {
	s, err := deps.open(clientTag)
	if err != nil {
		return err
	}
	s.fillTeams(cmd)
	ctx, cancel := call(cmd)
	defer cancel()
	opts := client.ListOptions{Folder: model.FolderAll, All: true, Limit: maxInboxLimit}
	var hs []accounts.Header
	var failed []accounts.Failure
	if account(cmd) == "" && !s.set.Single() {
		if hs, _, failed, err = s.set.List(ctx, opts); err != nil {
			return err
		}
	} else {
		c, acc, err := s.set.ForName(account(cmd))
		if err != nil {
			return err
		}
		list, err := c.List(ctx, opts)
		if err != nil {
			return err
		}
		hs = accounts.Tag(acc, list.Messages)
	}
	ts := groupAccountThreads(hs)
	if len(ts) > limit {
		ts = ts[:limit]
	}
	mode := deps.outputMode(cmd)
	var self []string
	if mode.Human {
		self = s.selfNames(ctx, listedAccounts(hs))
	}
	if err := mode.print(cmd, formatThreads(ts, failed, mode, self, time.Now(), deps.stdoutWidth(mode))); err != nil {
		return err
	}
	if s.listErr != nil || len(ts) == 0 {
		return s.listErr
	}
	last := make([]accounts.Header, len(ts))
	for i, t := range ts {
		last[i] = accounts.Header{Account: t.Account, Team: t.Team, Header: t.Last}
	}
	return saveList(s.listPath, newWorkList(model.FolderAll, last))
}

// groupAccountThreads groups the letters of each account into threads and merges them, the most
// recently active first.
func groupAccountThreads(hs []accounts.Header) []human.Thread {
	byAccount := map[string][]api.Header{}
	teams := map[string]string{}
	var order []string
	for _, h := range hs {
		if _, ok := byAccount[h.Account]; !ok {
			order = append(order, h.Account)
		}
		byAccount[h.Account] = append(byAccount[h.Account], h.Header)
		teams[h.Account] = h.Team
	}
	var out []human.Thread
	for _, acc := range order {
		for _, t := range human.GroupThreads(byAccount[acc]) {
			t.Account, t.Team = acc, teams[acc]
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Last, out[j].Last
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return a.ID > b.ID
	})
	return out
}

// formatThreads renders the thread list: for an agent after the warning that subjects are
// other people's text, then the accounts that did not answer.
func formatThreads(ts []human.Thread, failed []accounts.Failure, mode outputMode, self []string, now time.Time, w int) string {
	var lines []string
	if !mode.Human {
		lines = append(lines, mcpserver.InboxWarning)
	}
	if len(ts) == 0 {
		lines = append(lines, "No threads.")
	}
	sh := human.NewShortener(human.ThreadAddresses(ts)).WithSelf(self...)
	for i, t := range ts {
		rows := human.ThreadRow(t, i+1, sh, now, w, mode.Styles)
		lines = append(lines, rows[0], rows[1])
	}
	if len(failed) > 0 {
		lines = append(lines, mcpserver.FormatUnavailable(failed))
	}
	return strings.Join(lines, "\n")
}

// stdoutWidth is the width of the terminal on stdout; defaultWidth when it is not one.
func (d Deps) stdoutWidth(mode outputMode) int {
	if f, ok := d.Stdout.(*os.File); ok && mode.Human {
		if w, _, err := term.GetSize(f.Fd()); err == nil && w > 0 {
			return w
		}
	}
	return defaultWidth
}
