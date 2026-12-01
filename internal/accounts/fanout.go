package accounts

import (
	"context"
	"sort"
	"sync"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// Header is a letter header with the team of the account it was listed from.
type Header struct {
	Team string
	api.Header
}

// Failure is an account that did not answer.
type Failure struct {
	Account string
	Err     error
}

// List lists letters of every account at once and merges them newest first, cut to opts.Limit
// (if positive). Accounts that fail are returned as failures, in config order; the rest still count.
func (s *Set) List(ctx context.Context, opts client.ListOptions) ([]Header, []Failure) {
	entries := s.All()
	lists := make([][]Header, len(entries))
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
			lists[i] = Tag(e.Account.Team, list.Messages)
		}()
	}
	wg.Wait()
	var merged []Header
	for _, l := range lists {
		merged = append(merged, l...)
	}
	sort.SliceStable(merged, func(a, b int) bool { return merged[a].CreatedAt.After(merged[b].CreatedAt) })
	if opts.Limit > 0 && len(merged) > opts.Limit {
		merged = merged[:opts.Limit]
	}
	return merged, failures(entries, errs)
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

// Tag pairs headers of one account with its team.
func Tag(team string, hs []api.Header) []Header {
	out := make([]Header, len(hs))
	for i, h := range hs {
		out[i] = Header{Team: team, Header: h}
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
