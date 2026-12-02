package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// refSep separates the team from the letter id in a message reference: "corp#12".
const refSep = "#"

// ErrAmbiguousRef is returned for a bare letter number when several accounts could own it.
var ErrAmbiguousRef = errors.New("ambiguous with several accounts")

// MessageRef names a letter on the server of a team: letter ids are unique only within one server.
type MessageRef struct {
	Team string
	ID   int64
}

// String renders the reference as "<team>#<id>".
func (r MessageRef) String() string { return r.Team + refSep + strconv.FormatInt(r.ID, 10) }

// ParseMessageRef parses "<team>#<id>". A bare id ("12" or "#12") is accepted only when
// onlyTeam is set (the client has a single account, or the account was chosen explicitly).
func ParseMessageRef(s, onlyTeam string) (MessageRef, error) {
	team, idText, hasTeam := strings.Cut(s, refSep)
	if !hasTeam {
		idText, team = team, ""
	}
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 {
		return MessageRef{}, fmt.Errorf("bad letter number %q: want <team>#<id>, e.g. corp#12", s)
	}
	if team == "" {
		if onlyTeam == "" {
			return MessageRef{}, fmt.Errorf("letter number %q is %w: write <team>#<id>, e.g. corp#%d", s, ErrAmbiguousRef, id)
		}
		team = onlyTeam
	}
	if err := ValidateName(team); err != nil {
		return MessageRef{}, fmt.Errorf("bad team in letter number %q: %w", s, err)
	}
	return MessageRef{Team: team, ID: id}, nil
}

// rangeSep separates the ends of a letter range: "4-8".
const rangeSep = "-"

// MessageSelector is one letter (From == To) or the letter numbers From..To of a team.
type MessageSelector struct {
	Team     string
	From, To int64
	Range    bool // written as a range, even "7-7": lenient, unlike a single number
}

// ParseMessageSelector parses a letter number as ParseMessageRef does, or a range of them:
// "<team>#<from>-<to>" or, under the same conditions as a bare id, "<from>-<to>".
func ParseMessageSelector(s, onlyTeam string) (MessageSelector, error) {
	team, idText, hasTeam := strings.Cut(s, refSep)
	if !hasTeam {
		idText, team = team, ""
	}
	prefix := ""
	if hasTeam {
		prefix = team + refSep
	}
	fromText, toText, isRange := strings.Cut(idText, rangeSep)
	from, err := ParseMessageRef(prefix+fromText, onlyTeam)
	if err != nil {
		if isRange && !errors.Is(err, ErrAmbiguousRef) {
			return MessageSelector{}, badRange(s)
		}
		return MessageSelector{}, err
	}
	if !isRange {
		return MessageSelector{Team: from.Team, From: from.ID, To: from.ID}, nil
	}
	to, err := ParseMessageRef(prefix+toText, onlyTeam)
	if err != nil || to.ID < from.ID {
		return MessageSelector{}, badRange(s)
	}
	return MessageSelector{Team: from.Team, From: from.ID, To: to.ID, Range: true}, nil
}

func badRange(s string) error {
	return fmt.Errorf("bad letter range %q: want <from>-<to> with from <= to, e.g. 4-8 or corp#4-8", s)
}
