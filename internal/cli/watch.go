package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/mcpserver"
	"github.com/shidoh/tamx/internal/safetext"
)

const defaultWatchLimit = 50

const watchLong = `Print new letters as they arrive, one line each, until interrupted. The watch starts now:
letters already there are not printed; --since TEAM#ID prints those after that letter first.
Watching does not mark letters read.

--once exits after the first letters (or after --timeout with nothing printed), so a script or a
harness can wait for mail in the background: tamx watch --once --json.`

func newWatchCmd(deps Deps) *cobra.Command {
	var folder, from, since string
	var unread, all, asJSON, once bool
	var limit int
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "watch",
		Short: "Print new letters as they arrive (of all accounts unless --account)",
		Long:  watchLong,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if limit < 1 || limit > maxInboxLimit {
				return fmt.Errorf("--limit must be 1..%d", maxInboxLimit)
			}
			if timeout < 0 || (timeout > 0 && !once) {
				return errors.New("--timeout needs --once and must not be negative")
			}
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			s.fillTeams(cmd)
			targets, err := watchTargets(cmd, s, since)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
			opts := client.WatchOptions{Folder: folder, From: from, Unread: unread, All: all, Limit: limit}
			p := &watchPrinter{cmd: cmd, json: asJSON}
			return follow(ctx, targets, opts, p, once)
		},
	}
	cmd.Flags().StringVar(&folder, "folder", "Inbox", "folder to watch (* for every folder)")
	cmd.Flags().StringVar(&from, "from", "", "only letters from this sender")
	cmd.Flags().BoolVar(&unread, "unread", false, "only letters that arrive unread (rules may file them read)")
	cmd.Flags().BoolVar(&all, "all", false, "also letters sent to your other endpoints")
	cmd.Flags().StringVar(&since, "since", "", "first print the letters after this one (TEAM#ID)")
	cmd.Flags().IntVar(&limit, "limit", defaultWatchLimit, "most letters printed at once")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print one JSON object per letter")
	cmd.Flags().BoolVar(&once, "once", false, "exit after the first letters")
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "with --once: give up after this long (default: wait until a letter comes)")
	return cmd
}

// watchTarget is an account to watch and where its watch starts.
type watchTarget struct {
	entry accounts.Entry
	start client.WatchOptions
}

// watchTargets picks the accounts to watch: that of --since, of --account, or every account.
func watchTargets(cmd *cobra.Command, s session, since string) ([]watchTarget, error) {
	now := client.WatchOptions{FromNow: true}
	if since != "" {
		c, acc, id, err := s.set.ForRef(since, account(cmd))
		if err != nil {
			return nil, err
		}
		return []watchTarget{{accounts.Entry{Account: acc, Client: c}, client.WatchOptions{After: id}}}, nil
	}
	if account(cmd) != "" || s.set.Single() {
		c, acc, err := s.set.ForName(account(cmd))
		if err != nil {
			return nil, err
		}
		return []watchTarget{{accounts.Entry{Account: acc, Client: c}, now}}, nil
	}
	var out []watchTarget
	for _, e := range s.set.All() {
		if _, _, err := s.set.ForName(e.Account.Name); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: not watching account %s: %v\n", e.Account.Name, err)
			continue
		}
		out = append(out, watchTarget{e, now})
	}
	if len(out) == 0 {
		return nil, errors.New("no account to watch")
	}
	return out, nil
}

// follow watches the targets and prints what arrives until ctx ends (exit 0), or with once after
// the first letters. An account whose watch fails for good is reported and dropped; when none is
// left, the first such failure is the error.
func follow(ctx context.Context, targets []watchTarget, opts client.WatchOptions, p *watchPrinter, once bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := make(chan accounts.Batch)
	for _, t := range targets {
		o := opts
		o.After, o.FromNow = t.start.After, t.start.FromNow
		go accounts.Follow(ctx, t.entry, o, out)
	}
	var firstErr error
	for running := len(targets); running > 0; {
		select {
		case <-ctx.Done():
			return nil
		case b := <-out:
			if b.Err != nil {
				running--
				firstErr = firstOf(firstErr, b.Err)
				if len(targets) > 1 && !unknownSender(b.Err) {
					fmt.Fprintf(p.cmd.ErrOrStderr(), "warning: account %s stopped watching: %s\n", b.Account, safetext.Line(b.Err.Error(), maxErrorRunes))
				}
				continue
			}
			if err := p.print(b.Headers); err != nil {
				return err
			}
			if once {
				return nil
			}
		}
	}
	return firstErr
}

func firstOf(first, next error) error {
	if first != nil {
		return first
	}
	return next
}

// unknownSender is a --from naming nobody on that account's server: the other accounts may know him.
func unknownSender(err error) bool {
	var ae *client.APIError
	return errors.As(err, &ae) && ae.Code == api.CodeUnknownRecipients
}

// watchPrinter prints letters as inbox lines, the first led by the untrusted-content warning,
// or as JSON lines.
type watchPrinter struct {
	cmd    *cobra.Command
	json   bool
	warned bool
}

// watchLine is one letter in tamx watch --json.
type watchLine struct {
	Account string `json:"account"`
	Team    string `json:"team,omitempty"`
	Ref     string `json:"ref"`
	api.Header
}

func (p *watchPrinter) print(hs []accounts.Header) error {
	w := p.cmd.OutOrStdout()
	if p.json {
		enc := json.NewEncoder(w)
		for _, h := range hs {
			if err := enc.Encode(watchLine{Account: h.Account, Team: h.Team, Ref: mcpserver.Ref(h.Team, h.ID), Header: h.Header}); err != nil {
				return err
			}
		}
		return nil
	}
	if !p.warned {
		p.warned = true
		if _, err := fmt.Fprintln(w, mcpserver.InboxWarning); err != nil {
			return err
		}
	}
	for _, h := range hs {
		if _, err := fmt.Fprintln(w, mcpserver.FormatHeaderLine(h)); err != nil {
			return err
		}
	}
	return nil
}
