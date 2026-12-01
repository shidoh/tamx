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
	// ErrBadEndpoint means an endpoint name does not match "<harness>.<machine>".
	ErrBadEndpoint = errors.New("bad_endpoint")
)

var (
	namePattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
	endpointPattern = regexp.MustCompile(`^[a-z0-9-]{1,32}\.[a-z0-9-]{1,32}$`)
	endpointBadRune = regexp.MustCompile(`[^a-z0-9-]`)
)

// endpointSep separates a person's name from an endpoint in an address: "name+harness.machine".
const endpointSep = "+"

// Address identifies a user or group within a team; Endpoint, when set, targets one harness on one machine of a user.
type Address struct{ Name, Endpoint, Team string }

// Local renders the address without the team: name or name+endpoint.
func (a Address) Local() string {
	if a.Endpoint == "" {
		return a.Name
	}
	return a.Name + endpointSep + a.Endpoint
}

// String renders the address as name[+endpoint]@team.
func (a Address) String() string { return a.Local() + "@" + a.Team }

// ValidateEndpoint checks an endpoint name "<harness>.<machine>".
func ValidateEndpoint(s string) error {
	if !endpointPattern.MatchString(s) {
		return fmt.Errorf("%w: %q (want <harness>.<machine> of [a-z0-9-])", ErrBadEndpoint, s)
	}
	return nil
}

// SplitLocal splits a stored address "name" or "name+endpoint" into its parts.
func SplitLocal(s string) (name, endpoint string) {
	name, endpoint, _ = strings.Cut(s, endpointSep)
	return name, endpoint
}

// EndpointPart normalises one endpoint segment: lowercase, every character outside [a-z0-9-] becomes "-".
func EndpointPart(s string) string {
	return endpointBadRune.ReplaceAllString(strings.ToLower(s), "-")
}

// EndpointName builds the endpoint of a harness on a machine from two EndpointPart segments.
func EndpointName(client, machine string) (string, error) {
	name := EndpointPart(client) + "." + EndpointPart(machine)
	if err := ValidateEndpoint(name); err != nil {
		return "", err
	}
	return name, nil
}

// ValidateName checks a user or group name.
func ValidateName(s string) error {
	if !namePattern.MatchString(s) {
		return fmt.Errorf("%w: %q", ErrBadName, s)
	}
	return nil
}

// ParseAddress parses "name[+endpoint][@team]". The team, when given, must equal defaultTeam.
func ParseAddress(s, defaultTeam string) (Address, error) {
	local, team, hasTeam := strings.Cut(s, "@")
	if hasTeam && team != defaultTeam {
		return Address{}, fmt.Errorf("%w: %q", ErrUnknownTeam, team)
	}
	name, endpoint, hasEndpoint := strings.Cut(local, endpointSep)
	if err := ValidateName(name); err != nil {
		return Address{}, err
	}
	if hasEndpoint {
		if err := ValidateEndpoint(endpoint); err != nil {
			return Address{}, err
		}
	}
	return Address{Name: name, Endpoint: endpoint, Team: defaultTeam}, nil
}
