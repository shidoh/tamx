package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/model"
)

// refHelp describes the letter arguments of read, reply, move, delete and the thread commands.
const refHelp = "a letter is given by its number as listings show it: 57, or corp#57 when you have several " +
	"accounts (a bare number is then the letter of the account that has it); 4-8 (corp#4-8) where several " +
	"are taken covers the numbers from 4 to 8"

// maxRangesPerCall is the most ranges one move or delete request may carry (the server's cap).
const maxRangesPerCall = 100

// letter resolves the argument of a command that takes one letter. A bare number with several
// accounts is looked up on all of them: the one account that has the letter is taken.
func (s session) letter(cmd *cobra.Command, arg, explicit string) (*client.Client, config.Account, int64, error) {
	c, acc, id, err := s.set.ForRef(arg, explicit)
	if !errors.Is(err, model.ErrAmbiguousRef) {
		return c, acc, id, err
	}
	return s.locate(cmd, arg)
}

// locate finds the account that has letter arg (a bare number) by asking every usable account's
// server at once; exactly one must have it. Only a "not found" answer counts as not having it: an
// account that does not answer could hold the letter meant, so then nothing is guessed.
func (s session) locate(cmd *cobra.Command, arg string) (*client.Client, config.Account, int64, error) {
	arg = strings.TrimPrefix(arg, "#")
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil || id <= 0 {
		return nil, config.Account{}, 0, fmt.Errorf("bad letter number %q: want a number such as 57 or corp#57", arg)
	}
	ctx, cancel := call(cmd)
	defer cancel()
	all := s.set.Usable()
	errs := make([]error, len(all))
	var wg sync.WaitGroup
	for i, e := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.Client.Get(ctx, id)
		}()
	}
	wg.Wait()
	var found, unsure []accounts.Entry
	var why []string
	for i, e := range all {
		switch {
		case errs[i] == nil:
			found = append(found, e)
		case !isNotFound(errs[i]):
			unsure = append(unsure, e)
			why = append(why, fmt.Sprintf("%s did not answer (%s)", e.Account.Name, field(errs[i].Error())))
		}
	}
	switch {
	case len(found) == 1 && len(unsure) == 0:
		return found[0].Client, found[0].Account, id, nil
	case len(found) == 0 && len(unsure) == 0:
		return nil, config.Account{}, 0, fmt.Errorf("no letter %d in any of your accounts", id)
	}
	refs := make([]string, 0, len(found)+len(unsure))
	for _, e := range append(found, unsure...) {
		refs = append(refs, teamOf(e.Account)+"#"+arg)
	}
	if len(unsure) > 0 {
		return nil, config.Account{}, 0, fmt.Errorf("letter %d: %s, so it may be there: write %s",
			id, strings.Join(why, "; "), strings.Join(refs, " or "))
	}
	return nil, config.Account{}, 0, fmt.Errorf("letter %d is in several of your accounts: write %s", id, strings.Join(refs, " or "))
}

// isNotFound reports whether err is the server's answer that the letter is not there for you.
func isNotFound(err error) bool {
	var apiErr *client.APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

// teamOf is the team of an account as letter numbers name it; the account name stands in while
// the team is unknown.
func teamOf(acc config.Account) string {
	if acc.Team != "" {
		return acc.Team
	}
	return acc.Name
}

// selections resolves the arguments of move and delete, grouped by account in order of first
// appearance. A single letter is strict (it must be acted on, or nothing is); a range is lenient
// letter by letter. A bare number with several accounts is the letter of the account that has
// it; a bare range there must name its team.
func (s session) selections(cmd *cobra.Command, args []string, explicit string) ([]accounts.Selection, error) {
	var out []accounts.Selection
	index := map[string]int{}
	add := func(c *client.Client, acc config.Account) *accounts.Selection {
		i, ok := index[acc.Name]
		if !ok {
			i = len(out)
			index[acc.Name] = i
			out = append(out, accounts.Selection{Account: acc, Client: c})
		}
		return &out[i]
	}
	for _, arg := range args {
		sels, err := s.set.GroupSelectors([]string{arg}, explicit)
		switch {
		case errors.Is(err, model.ErrAmbiguousRef) && strings.Contains(arg, "-"):
			return nil, s.ambiguousRange(arg)
		case errors.Is(err, model.ErrAmbiguousRef):
			c, acc, id, err := s.locate(cmd, arg)
			if err != nil {
				return nil, err
			}
			dst := add(c, acc)
			dst.IDs = append(dst.IDs, id)
			continue
		case err != nil:
			return nil, err
		}
		for _, sel := range sels {
			dst := add(sel.Client, sel.Account)
			dst.IDs = append(dst.IDs, sel.IDs...)
			dst.Ranges = append(dst.Ranges, sel.Ranges...)
		}
	}
	return out, nil
}

// ambiguousRange refuses a bare range with several accounts, naming the ranges to write.
func (s session) ambiguousRange(arg string) error {
	var refs []string
	for _, e := range s.set.Usable() {
		refs = append(refs, teamOf(e.Account)+"#"+arg)
	}
	return fmt.Errorf("range %s: you have several accounts, write %s", arg, strings.Join(refs, " or "))
}

// requests splits a selection into requests the server accepts: at most maxRangesPerCall ranges
// each; the listed ids go with the first.
func requests(sel accounts.Selection) []accounts.Selection {
	if len(sel.Ranges) <= maxRangesPerCall {
		return []accounts.Selection{sel}
	}
	var out []accounts.Selection
	for start := 0; start < len(sel.Ranges); start += maxRangesPerCall {
		part := accounts.Selection{Account: sel.Account, Client: sel.Client,
			Ranges: sel.Ranges[start:min(start+maxRangesPerCall, len(sel.Ranges))]}
		if start == 0 {
			part.IDs = sel.IDs
		}
		out = append(out, part)
	}
	return out
}

// threadOf resolves a letter argument to its account's client and the letter's thread.
func (s session) threadOf(ctx context.Context, cmd *cobra.Command, arg, explicit string) (*client.Client, int64, error) {
	c, _, id, err := s.letter(cmd, arg, explicit)
	if err != nil {
		return nil, 0, err
	}
	m, err := c.Get(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return c, m.ThreadID, nil
}
