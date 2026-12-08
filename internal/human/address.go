// Package human renders mail for a person reading a terminal: threads, short addresses, styled
// rows. Agents never see it: the MCP server and the CLI's plain output keep their own formats.
package human

import "strings"

// Shortener shortens the addresses of one listing. An endpoint is "<harness>.<machine>"; the
// machine is dropped, so "jack+claude-code.mbp-m5" reads "jack/claude-code". Addresses of the
// listing that would read the same once short are shown in full, so they stay apart.
type Shortener struct {
	full map[string]bool // addresses kept in full
}

// NewShortener prepares the short forms of addrs, the addresses one listing shows.
func NewShortener(addrs []string) Shortener {
	byShort := map[string]map[string]bool{}
	for _, a := range addrs {
		s := shorten(a)
		if byShort[s] == nil {
			byShort[s] = map[string]bool{}
		}
		byShort[s][a] = true
	}
	full := map[string]bool{}
	for _, set := range byShort {
		if len(set) < 2 {
			continue
		}
		for a := range set {
			full[a] = true
		}
	}
	return Shortener{full: full}
}

// Short is addr as the listing shows it.
func (s Shortener) Short(addr string) string {
	if s.full[addr] {
		return addr
	}
	return shorten(addr)
}

// shorten turns "name+harness.machine@team" into "name/harness@team"; a name without an
// endpoint stays as it is.
func shorten(addr string) string {
	local, team, hasTeam := strings.Cut(addr, "@")
	name, endpoint, ok := strings.Cut(local, "+")
	if !ok {
		return addr
	}
	harness, _, _ := strings.Cut(endpoint, ".")
	out := name + "/" + harness
	if hasTeam {
		out += "@" + team
	}
	return out
}
