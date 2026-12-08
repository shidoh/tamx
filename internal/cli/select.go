package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
)

// refHelp describes the letter arguments of read, reply, move and delete.
const refHelp = "a letter is given by its position in the last listing of tamx inbox or tamx threads (the newest letter of each thread), or of tamx thread on a terminal (3, or 4-8 where several are taken), " +
	"or by its letter number <team>#<id> (corp#57; #57 with one account or --account)"

// maxRangesPerCall is the most ranges one move or delete request may carry (the server's cap).
const maxRangesPerCall = 100

// isLetterNumber reports whether a letter argument is a letter number ("corp#57", "#57",
// "corp#4-8") rather than a position in the last listing ("3", "4-8").
func isLetterNumber(arg string) bool { return strings.Contains(arg, "#") }

// parsePositions parses a position "3" or a range of positions "4-8".
func parsePositions(s string) (from, to int, isRange bool, err error) {
	fromText, toText, isRange := strings.Cut(s, "-")
	from, err = parsePosition(fromText)
	if err != nil {
		return 0, 0, false, badPosition(s, isRange)
	}
	if !isRange {
		return from, from, false, nil
	}
	to, err = parsePosition(toText)
	if err != nil || to < from {
		return 0, 0, false, badPosition(s, true)
	}
	return from, to, true, nil
}

func parsePosition(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("bad position %q", s)
	}
	return n, nil
}

func badPosition(s string, isRange bool) error {
	if isRange {
		return fmt.Errorf("bad position range %q: want <from>-<to> with 1 <= from <= to, e.g. 4-8", s)
	}
	return fmt.Errorf("bad position %q: want a line number of tamx inbox, e.g. 3, or a letter number, e.g. corp#57", s)
}

// lastList reads the last listing once per command.
type lastList struct {
	path   string
	err    error // why the caller has no listing path
	loaded *workList
}

func (s session) lastList() lastList { return lastList{path: s.listPath, err: s.listErr} }

func (l *lastList) letters(from, to int) ([]listedLetter, error) {
	if l.err != nil {
		return nil, l.err
	}
	if l.loaded == nil {
		wl, err := loadList(l.path)
		if err != nil {
			return nil, err
		}
		l.loaded = &wl
	}
	return l.loaded.at(from, to)
}

// listedAccount returns the account of a listed letter, checking it against --account.
func (s session) listedAccount(l listedLetter, explicit string) (*client.Client, config.Account, error) {
	if explicit != "" && explicit != l.Account {
		return nil, config.Account{}, fmt.Errorf("the listed letter %s is of account %s, not of --account %s",
			refOf(l), l.Account, explicit)
	}
	return s.set.ForName(l.Account)
}

func refOf(l listedLetter) string {
	if l.Team == "" {
		return "#" + strconv.FormatInt(l.ID, 10)
	}
	return l.Team + "#" + strconv.FormatInt(l.ID, 10)
}

// letter resolves the argument of a command that takes one letter (read, reply).
func (s session) letter(arg, explicit string) (*client.Client, config.Account, int64, error) {
	if isLetterNumber(arg) {
		return s.set.ForRef(arg, explicit)
	}
	from, to, isRange, err := parsePositions(arg)
	if err != nil {
		return nil, config.Account{}, 0, err
	}
	if isRange {
		return nil, config.Account{}, 0, fmt.Errorf("%q names several letters; this command takes one letter", arg)
	}
	list := s.lastList()
	ls, err := list.letters(from, to)
	if err != nil {
		return nil, config.Account{}, 0, err
	}
	c, acc, err := s.listedAccount(ls[0], explicit)
	if err != nil {
		return nil, config.Account{}, 0, err
	}
	return c, acc, ls[0].ID, nil
}

// selections resolves the arguments of move and delete, grouped by account in order of first
// appearance. A single position or letter number is strict (it must be acted on, or nothing is);
// a range of positions is lenient letter by letter, as a range of letter numbers is.
func (s session) selections(args []string, explicit string) ([]accounts.Selection, error) {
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
	list := s.lastList()
	for _, arg := range args {
		if isLetterNumber(arg) {
			sels, err := s.set.GroupSelectors([]string{arg}, explicit)
			if err != nil {
				return nil, err
			}
			for _, sel := range sels {
				dst := add(sel.Client, sel.Account)
				dst.IDs = append(dst.IDs, sel.IDs...)
				dst.Ranges = append(dst.Ranges, sel.Ranges...)
			}
			continue
		}
		from, to, isRange, err := parsePositions(arg)
		if err != nil {
			return nil, err
		}
		ls, err := list.letters(from, to)
		if err != nil {
			return nil, err
		}
		for _, l := range ls {
			c, acc, err := s.listedAccount(l, explicit)
			if err != nil {
				return nil, err
			}
			dst := add(c, acc)
			if isRange {
				// one letter wide: a range of positions never reaches letters that were not listed
				dst.Ranges = append(dst.Ranges, api.IDRange{From: l.ID, To: l.ID})
			} else {
				dst.IDs = append(dst.IDs, l.ID)
			}
		}
	}
	return out, nil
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

// threadOf resolves a letter argument (position or letter number) to its account's client and
// the letter's thread.
func (s session) threadOf(ctx context.Context, arg, explicit string) (*client.Client, int64, error) {
	c, _, id, err := s.letter(arg, explicit)
	if err != nil {
		return nil, 0, err
	}
	m, err := c.Get(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return c, m.ThreadID, nil
}

// sentFolder is the folder of letters the user wrote: its letters are the recipients' copies.
const sentFolder = "Sent"

// errSentCopies refuses to move or delete (for oneself) letters taken from a Sent listing.
var errSentCopies = errors.New("the last list is your Sent folder: those letters are the recipients' copies, " +
	"so you can neither move nor delete them (a letter you also received is in your Inbox; " +
	"an administrator or the manager of its groups can delete it for everyone with --everyone)")

// checkNotSent fails when any argument is a position and the last listing was the Sent folder.
func (s session) checkNotSent(args []string) error {
	for _, arg := range args {
		if isLetterNumber(arg) {
			continue
		}
		if s.listErr != nil {
			return nil // resolving the position reports it
		}
		l, err := loadList(s.listPath)
		if err != nil {
			return nil // resolving the position reports it
		}
		if l.Folder == sentFolder {
			return errSentCopies
		}
		return nil
	}
	return nil
}
