package accounts

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
)

// Header is a letter header with the account it was listed from and that account's team.
type Header struct {
	Account string
	Team    string
	api.Header
}

// Failure is an account that did not answer.
type Failure struct {
	Account string
	Err     error
}

// List lists letters of every account at once and merges them newest first, cut to opts.Limit
// (if positive). Accounts that fail are returned as failures, in config order; the rest still count.
// With opts.From, an account that does not know the sender just has no letters from him; only a
// sender unknown to every account is an error (that of the first account).
// Totals adds up the letter counts the answering accounts reported for a listing.
type Totals struct{ Total, Unread int }

func (s *Set) List(ctx context.Context, opts client.ListOptions) ([]Header, Totals, []Failure, error) {
	entries := s.All()
	lists := make([][]Header, len(entries))
	totals := make([]Totals, len(entries))
	errs := make([]error, len(entries))
	var wg sync.WaitGroup
	for i, e := range entries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.refusal(e.Account.Name); err != nil {
				errs[i] = err
				return
			}
			list, err := e.Client.List(ctx, opts)
			if err != nil {
				errs[i] = err
				return
			}
			lists[i] = Tag(e.Account, list.Messages)
			totals[i] = Totals{Total: list.Total, Unread: list.Unread}
		}()
	}
	wg.Wait()
	if opts.From != "" {
		if err := dropUnknownSender(errs); err != nil {
			return nil, Totals{}, nil, err
		}
	}
	var (
		merged []Header
		sum    Totals
	)
	for i, l := range lists {
		merged = append(merged, l...)
		sum.Total += totals[i].Total
		sum.Unread += totals[i].Unread
	}
	sort.SliceStable(merged, func(a, b int) bool { return merged[a].CreatedAt.After(merged[b].CreatedAt) })
	if opts.Limit > 0 && len(merged) > opts.Limit {
		merged = merged[:opts.Limit]
	}
	return merged, sum, failures(entries, errs), nil
}

// dropUnknownSender clears the unknown_recipients errors of a --from listing, unless every
// account returned one: then it returns the first.
func dropUnknownSender(errs []error) error {
	unknown := 0
	for _, err := range errs {
		if isUnknownRecipients(err) {
			unknown++
		}
	}
	if unknown == len(errs) && unknown > 0 {
		return errs[0]
	}
	for i, err := range errs {
		if isUnknownRecipients(err) {
			errs[i] = nil
		}
	}
	return nil
}

func isUnknownRecipients(err error) bool {
	var ae *client.APIError
	return errors.As(err, &ae) && ae.Code == api.CodeUnknownRecipients
}

// Directory is the directory of one account.
type Directory struct {
	Account, Team string
	api.Directory
}

// Directories fetches the directory of every account at once, in config order.
func (s *Set) Directories(ctx context.Context) ([]Directory, []Failure) {
	entries := s.All()
	dirs := make([]*Directory, len(entries))
	errs := make([]error, len(entries))
	var wg sync.WaitGroup
	for i, e := range entries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.refusal(e.Account.Name); err != nil {
				errs[i] = err
				return
			}
			d, err := e.Client.Directory(ctx)
			if err != nil {
				errs[i] = err
				return
			}
			dirs[i] = &Directory{Account: e.Account.Name, Team: e.Account.Team, Directory: d}
		}()
	}
	wg.Wait()
	var out []Directory
	for _, d := range dirs {
		if d != nil {
			out = append(out, *d)
		}
	}
	return out, failures(entries, errs)
}

// Tag pairs headers of one account with the account and its team.
func Tag(acc config.Account, hs []api.Header) []Header {
	out := make([]Header, len(hs))
	for i, h := range hs {
		out[i] = Header{Account: acc.Name, Team: acc.Team, Header: h}
	}
	return out
}

func failures(entries []Entry, errs []error) []Failure {
	var out []Failure
	for i, err := range errs {
		if err != nil {
			out = append(out, Failure{Account: entries[i].Account.Name, Err: err})
		}
	}
	return out
}
