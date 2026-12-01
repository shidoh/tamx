package model

import (
	"fmt"
	"strconv"
	"strings"
)

// refSep separates the team from the letter id in a message reference: "corp#12".
const refSep = "#"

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
			return MessageRef{}, fmt.Errorf("letter number %q is ambiguous with several accounts: write <team>#<id>, e.g. corp#%d", s, id)
		}
		team = onlyTeam
	}
	if err := ValidateName(team); err != nil {
		return MessageRef{}, fmt.Errorf("bad team in letter number %q: %w", s, err)
	}
	return MessageRef{Team: team, ID: id}, nil
}
