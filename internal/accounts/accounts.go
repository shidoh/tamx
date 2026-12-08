// Package accounts holds one API client per configured account and picks the account for a call:
// by name, by the teams of the recipients, or by the team in a letter number ("corp#12").
package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/config"
	"github.com/shidoh/tamx/internal/model"
)

// Entry is one account with its client.
type Entry struct {
	Account config.Account
	Client  *client.Client
}

// Set is the accounts of one client config. It is safe for concurrent use.
type Set struct {
	cfg config.Client

	mu      sync.Mutex
	entries []Entry
	refused map[string]error // accounts refused for this run, by name
}

// New builds a client for every account of cfg; every client names endpoint on its requests
// (one endpoint per machine and harness, shared by all accounts). A nil hc means http.DefaultClient.
// An account with a ca_file gets its own copy of hc that trusts it; if the file cannot be used,
// every call of that account fails with the reason, and the other accounts keep working.
func New(cfg config.Client, hc *http.Client, endpoint string) (*Set, error) {
	if len(cfg.Accounts) == 0 {
		return nil, config.ErrNotConfigured
	}
	if _, err := cfg.Account(""); err != nil {
		return nil, err
	}
	entries := make([]Entry, len(cfg.Accounts))
	for i, a := range cfg.Accounts {
		c := client.New(a.ServerURL, a.Token, httpFor(hc, a))
		if endpoint != "" {
			c = c.WithEndpoint(endpoint)
		}
		entries[i] = Entry{Account: a, Client: c}
	}
	return &Set{cfg: cfg, entries: entries, refused: map[string]error{}}, nil
}

// httpFor returns hc for account a: with a's ca_file trusted, or failing every request if it can't be.
func httpFor(hc *http.Client, a config.Account) *http.Client {
	withCA, err := client.WithCAFile(hc, a.CAFile)
	if err != nil {
		return &http.Client{Transport: failing{fmt.Errorf("account %s: %w", a.Name, err)}}
	}
	return withCA
}

// failing is a transport that refuses every request with err.
type failing struct{ err error }

func (f failing) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		_ = req.Body.Close()
	}
	return nil, f.err
}

// All returns every account in config order.
func (s *Set) All() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry(nil), s.entries...)
}

// Single reports whether there is exactly one account.
func (s *Set) Single() bool { return len(s.All()) == 1 }

// ForName returns the account with the given name; an empty name means the default account.
func (s *Set) ForName(name string) (*client.Client, config.Account, error) {
	acc, err := s.cfg.Account(name)
	if err != nil {
		return nil, config.Account{}, err
	}
	if err := s.refusal(acc.Name); err != nil {
		return nil, config.Account{}, err
	}
	e, _ := s.find(func(e Entry) bool { return e.Account.Name == acc.Name })
	return e.Client, e.Account, nil
}

// Usable are the accounts not refused for this run, in config order.
func (s *Set) Usable() []Entry {
	var out []Entry
	for _, e := range s.All() {
		if s.refusal(e.Account.Name) == nil {
			out = append(out, e)
		}
	}
	return out
}

// refusal is the reason the account is refused for this run, nil if it is usable.
func (s *Set) refusal(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refused[name]
}

// ForRecipients picks the account a letter to `to` goes through. With explicit set, that account
// is used and every "@team" in the addresses must be its team. Otherwise the team named in the
// addresses decides; addresses without "@team" go through the same account, and with no team
// named at all the default account is used. Addresses of different teams are an error.
func (s *Set) ForRecipients(to []string, explicit string) (*client.Client, config.Account, error) {
	teams, err := recipientTeams(to)
	if err != nil {
		return nil, config.Account{}, err
	}
	if len(teams) > 1 {
		return nil, config.Account{}, differentTeams(teams)
	}
	if explicit != "" {
		c, acc, err := s.ForName(explicit)
		if err != nil {
			return nil, config.Account{}, err
		}
		for _, t := range teams {
			if t != acc.Team {
				return nil, config.Account{}, fmt.Errorf("recipient team %s is not team %s of account %s", t, acc.Team, acc.Name)
			}
		}
		return c, acc, nil
	}
	switch len(teams) {
	case 0:
		return s.ForName("")
	case 1:
		return s.ForTeam(teams[0])
	default:
		return nil, config.Account{}, differentTeams(teams)
	}
}

func differentTeams(teams []string) error {
	return fmt.Errorf("recipients belong to different teams (%s); send separate letters", strings.Join(teams, ", "))
}

// CheckRecipientTeams fails when the addresses name more than one team (or an empty one);
// it needs no account and no network, so callers run it before anything else.
func CheckRecipientTeams(to []string) error {
	teams, err := recipientTeams(to)
	if err != nil {
		return err
	}
	if len(teams) > 1 {
		return differentTeams(teams)
	}
	return nil
}

// ForTeam returns the account of the team; the default account wins if several share it.
func (s *Set) ForTeam(team string) (*client.Client, config.Account, error) {
	def, _ := s.cfg.Account("")
	if e, ok := s.find(func(e Entry) bool { return e.Account.Name == def.Name && e.Account.Team == team }); ok {
		return e.Client, e.Account, nil
	}
	if e, ok := s.find(func(e Entry) bool { return e.Account.Team == team }); ok {
		return e.Client, e.Account, nil
	}
	return nil, config.Account{}, fmt.Errorf("no account for team %s", team)
}

// ForRef resolves a letter number "<team>#<id>" to its account and id. A bare id is accepted with a
// single account or when explicit names the account.
func (s *Set) ForRef(ref, explicit string) (*client.Client, config.Account, int64, error) {
	var id int64
	c, acc, err := s.forTeamOf(ref, explicit, func(onlyTeam string) (string, error) {
		r, err := model.ParseMessageRef(ref, onlyTeam)
		id = r.ID
		return r.Team, err
	})
	if err != nil {
		return nil, config.Account{}, 0, err
	}
	return c, acc, id, nil
}

// forTeamOf picks the account of a letter number or range: parse reads its team, given the
// team a bare number stands for ("" when a bare number is ambiguous).
func (s *Set) forTeamOf(ref, explicit string, parse func(onlyTeam string) (string, error)) (*client.Client, config.Account, error) {
	var only *Entry
	if explicit != "" {
		c, acc, err := s.ForName(explicit)
		if err != nil {
			return nil, config.Account{}, err
		}
		only = &Entry{Account: acc, Client: c}
	} else if all := s.All(); len(all) == 1 {
		if err := s.refusal(all[0].Account.Name); err != nil {
			return nil, config.Account{}, err
		}
		only = &all[0]
	}
	onlyTeam := ""
	if only != nil {
		// a placeholder stands for a team not learned yet (old config, server not asked)
		onlyTeam = only.Account.Team
		if onlyTeam == "" {
			onlyTeam = only.Account.Name
		}
	}
	team, err := parse(onlyTeam)
	if err != nil {
		return nil, config.Account{}, err
	}
	if only != nil {
		if team != onlyTeam {
			return nil, config.Account{}, fmt.Errorf("letter %s is not from team %s of account %s", ref, only.Account.Team, only.Account.Name)
		}
		return only.Client, only.Account, nil
	}
	return s.ForTeam(team)
}

// ThreadOf resolves a letter number "<team>#<id>" to the client of its account and the letter's thread id.
func (s *Set) ThreadOf(ctx context.Context, ref, explicit string) (*client.Client, int64, error) {
	c, _, id, err := s.ForRef(ref, explicit)
	if err != nil {
		return nil, 0, err
	}
	m, err := c.Get(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return c, m.ThreadID, nil
}

// Announce asks /me on every account at once: the server learns this endpoint, and the account
// learns its team. It returns the error of each account that failed, by account name.
func (s *Set) Announce(ctx context.Context) map[string]error { return s.me(ctx, false) }

// FillTeams asks /me on the accounts whose team is not known yet (an old config) and remembers
// the teams in memory; the config file is not rewritten. It returns the errors by account name.
func (s *Set) FillTeams(ctx context.Context) map[string]error { return s.me(ctx, true) }

func (s *Set) me(ctx context.Context, onlyMissing bool) map[string]error {
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		errs    = map[string]error{}
		learned = map[int]string{} // entry index -> team
	)
	for i, e := range s.All() {
		if onlyMissing && e.Account.Team != "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			me, err := e.Client.Me(ctx)
			if err == nil {
				err = model.ValidateName(me.Team)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[e.Account.Name] = err
				return
			}
			learned[i] = me.Team
		}()
	}
	wg.Wait()
	s.takeTeams(learned, errs)
	return errs
}

// takeTeams stores the learned teams. Letter numbers carry only the team, so an account whose
// learned team another account already uses is refused for this run instead of guessing which
// of them a letter belongs to; its error goes into errs.
func (s *Set) takeTeams(learned map[int]string, errs map[string]error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	users := map[string][]string{} // team -> account names, in config order
	for i, e := range s.entries {
		team, ok := learned[i]
		if !ok {
			team = e.Account.Team
		}
		if team != "" {
			users[team] = append(users[team], e.Account.Name)
		}
	}
	for i, team := range learned {
		name := s.entries[i].Account.Name
		if other := otherThan(users[team], name); other != "" {
			err := fmt.Errorf("account %s already uses team %s", other, team)
			s.refused[name], errs[name] = err, err
			continue
		}
		s.entries[i].Account.Team = team
	}
}

func otherThan(names []string, name string) string {
	for _, n := range names {
		if n != name {
			return n
		}
	}
	return ""
}

// Joined returns the errors of FillTeams or Announce as one error, nil if there are none.
func Joined(errs map[string]error) error {
	names := make([]string, 0, len(errs))
	for n := range errs {
		names = append(names, n)
	}
	sort.Strings(names)
	list := make([]error, len(names))
	for i, n := range names {
		list[i] = fmt.Errorf("account %s: %w", n, errs[n])
	}
	return errors.Join(list...)
}

func (s *Set) find(match func(Entry) bool) (Entry, bool) {
	for _, e := range s.All() {
		if match(e) {
			return e, true
		}
	}
	return Entry{}, false
}

// recipientTeams returns the distinct teams named after "@" in the addresses, sorted.
func recipientTeams(to []string) ([]string, error) {
	seen := map[string]bool{}
	var teams []string
	for _, a := range to {
		i := strings.LastIndex(a, "@")
		if i < 0 {
			continue
		}
		t := a[i+1:]
		if t == "" {
			return nil, fmt.Errorf("address %q has an empty team", a)
		}
		if !seen[t] {
			seen[t] = true
			teams = append(teams, t)
		}
	}
	sort.Strings(teams)
	return teams, nil
}

// Group is letters of one account, for calls that take several ids.
type Group struct {
	Account config.Account
	Client  *client.Client
	IDs     []int64
}

// GroupRefs resolves letter numbers and groups them by account, in order of first appearance.
func (s *Set) GroupRefs(refs []string, explicit string) ([]Group, error) {
	var groups []Group
	index := map[string]int{}
	for _, r := range refs {
		c, acc, id, err := s.ForRef(r, explicit)
		if err != nil {
			return nil, err
		}
		i, ok := index[acc.Name]
		if !ok {
			i = len(groups)
			index[acc.Name] = i
			groups = append(groups, Group{Account: acc, Client: c})
		}
		groups[i].IDs = append(groups[i].IDs, id)
	}
	return groups, nil
}

// Selection is the letters of one account named by number and by range.
type Selection struct {
	Account config.Account
	Client  *client.Client
	IDs     []int64
	Ranges  []api.IDRange
}

// GroupSelectors resolves letter numbers and ranges ("4", "corp#4", "4-8", "corp#4-8") and
// groups them by account, in order of first appearance.
func (s *Set) GroupSelectors(refs []string, explicit string) ([]Selection, error) {
	var out []Selection
	index := map[string]int{}
	for _, r := range refs {
		var sel model.MessageSelector
		c, acc, err := s.forTeamOf(r, explicit, func(onlyTeam string) (string, error) {
			var err error
			sel, err = model.ParseMessageSelector(r, onlyTeam)
			return sel.Team, err
		})
		if err != nil {
			return nil, err
		}
		i, ok := index[acc.Name]
		if !ok {
			i = len(out)
			index[acc.Name] = i
			out = append(out, Selection{Account: acc, Client: c})
		}
		if sel.Range {
			out[i].Ranges = append(out[i].Ranges, api.IDRange{From: sel.From, To: sel.To})
		} else {
			out[i].IDs = append(out[i].IDs, sel.From)
		}
	}
	return out, nil
}

// InboxDir is where letters of the account are saved: <base>/<team>; the account name stands in
// while the team is unknown.
func InboxDir(base string, acc config.Account) string {
	sub := acc.Team
	if sub == "" {
		sub = acc.Name
	}
	return filepath.Join(base, sub)
}
