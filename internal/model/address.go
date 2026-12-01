// Package model holds the domain types shared by the tamx server and client.
package model

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	// ErrUnknownTeam means the address names a team other than the server's.
	ErrUnknownTeam = errors.New("unknown_team")
	// ErrBadName means a user or group name does not match the allowed pattern.
	ErrBadName = errors.New("bad_name")
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// Address identifies a user or group within a team.
type Address struct{ Name, Team string }

// String renders the address as name@team.
func (a Address) String() string { return a.Name + "@" + a.Team }

// ValidateName checks a user or group name.
func ValidateName(s string) error {
	if !namePattern.MatchString(s) {
		return fmt.Errorf("%w: %q", ErrBadName, s)
	}
	return nil
}

// ParseAddress parses "name" or "name@team". The team, when given, must equal defaultTeam.
func ParseAddress(s, defaultTeam string) (Address, error) {
	name, team, hasTeam := strings.Cut(s, "@")
	if hasTeam && team != defaultTeam {
		return Address{}, fmt.Errorf("%w: %q", ErrUnknownTeam, team)
	}
	if err := ValidateName(name); err != nil {
		return Address{}, err
	}
	return Address{Name: name, Team: defaultTeam}, nil
}
