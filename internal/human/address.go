// Package human renders mail for a person reading a terminal: threads, short addresses, styled
// rows. Agents never see it: the MCP server and the CLI's plain output keep their own formats.
package human

import "strings"

// Shortener shortens the addresses of one listing. An endpoint is "<harness>.<machine>"; the
// machine is dropped, so "jack+claude-code.mbp-m5" reads "jack/claude-code". Addresses of the
// listing that would read the same once short are shown in full, so they stay apart.
//
// With WithSelf, the reader's own addresses read "you": "you/claude-code" for one of their
// endpoints, "you" for the bare name.
type Shortener struct {
	full map[string]bool // addresses kept in full
	self map[string]bool // the reader's user names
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

// WithSelf returns s reading the addresses of the users names as "you"; empty names are
// ignored.
func (s Shortener) WithSelf(names ...string) Shortener {
	self := map[string]bool{}
	for n := range s.self {
		self[n] = true
	}
	for _, n := range names {
		if n != "" {
			self[n] = true
		}
	}
	return Shortener{full: s.full, self: self}
}

// knowsSelf reports whether WithSelf named the reader.
func (s Shortener) knowsSelf() bool { return len(s.self) > 0 }

// IsSelf reports whether addr belongs to the reader, at any of their endpoints.
func (s Shortener) IsSelf(addr string) bool {
	local, _, _ := strings.Cut(addr, "@")
	name, _, _ := strings.Cut(local, "+")
	return s.self[name]
}

// Short is addr as the listing shows it.
func (s Shortener) Short(addr string) string {
	if s.full[addr] {
		return addr
	}
	short := shorten(addr)
	if !s.IsSelf(addr) {
		return short
	}
	_, rest, _ := strings.Cut(short, "/")
	if rest == "" {
		return "you"
	}
	return "you/" + rest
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
