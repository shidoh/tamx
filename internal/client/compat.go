package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/shidoh/tamx/internal/safetext"
	"github.com/shidoh/tamx/internal/semver"
)

// Server releases that added what this client relies on.
const (
	DeleteSince = "0.2.0"
	RangesSince = "0.2.0"
	FeedSince   = "0.4.0" // folder=* lists every folder at once; older servers answer it with an empty list
	ThreadSince = "0.5.0" // thread= narrows a listing to one thread; older servers ignore it
	// WatchSince added GET /messages/watch; an older server takes "watch" for a letter number.
	WatchSince = "0.6.0"
	// SearchSince added q= to listings; an older server ignores it and lists every letter.
	SearchSince = "0.7.0"
	// CloseSince added closing threads (POST /threads/{id}/close and /reopen).
	CloseSince = "0.7.0"
	// TakeSince added taking threads (POST /threads/{id}/take and /drop).
	TakeSince = "0.7.0"
	// OwedSince added view=owed to listings; an older server refuses the view as unknown.
	OwedSince = "0.9.0"
)

// Names of those features in errors.
const (
	featureDelete = "delete"
	featureRanges = "letter ranges"
	featureThread = "threads"
	featureWatch  = "watch"
	featureSearch = "search"
	featureClose  = "closing threads"
	featureTake   = "taking threads"
	featureOwed   = "requests waiting for your answer"
)

// maxVersionRunes caps a server-sourced version quoted in an error.
const maxVersionRunes = 64

// OldServerError says the server runs a tamx too old for something the client asked of it.
type OldServerError struct {
	Server  string // the server URL
	Version string // the server's tamx version, "" when it names none
	Feature string
	Since   string // the first server release with Feature
	Err     error  // the server's own answer, nil when the request was not sent
}

func (e *OldServerError) Error() string {
	v := "version unknown"
	if e.Version != "" {
		v = safetext.Line(e.Version, maxVersionRunes)
	}
	return fmt.Sprintf("server %s (tamx %s) does not support %s; it needs tamx server %s or newer: ask the administrator to upgrade",
		e.Server, v, e.Feature, e.Since)
}

func (e *OldServerError) Unwrap() error { return e.Err }

// serverURL is the server address as configured, without the API prefix.
func (c *Client) serverURL() string { return strings.TrimSuffix(c.base, apiPrefix) }

// requireSince refuses, before sending, a feature the server is too old for. A server that
// names no release version (a development build) is trusted, and so is one that cannot be asked.
func (c *Client) requireSince(ctx context.Context, feature, since string) error {
	v, err := c.info(ctx)
	if err != nil {
		return nil //nolint:nilerr // the request itself reports an unreachable server
	}
	if cmp, ok := semver.Compare(v.Server, since); ok && cmp < 0 {
		return &OldServerError{Server: c.serverURL(), Version: v.Server, Feature: feature, Since: since}
	}
	return nil
}

// explainMissing turns a 404 or 405 answer for feature into an OldServerError, unless the
// server names a release that has the feature (then the answer is about the request itself).
func (c *Client) explainMissing(ctx context.Context, err error, feature, since string) error {
	var ae *APIError
	if !errors.As(err, &ae) || (ae.Status != http.StatusNotFound && ae.Status != http.StatusMethodNotAllowed) {
		return err
	}
	v, verr := c.info(ctx)
	if verr != nil {
		return err
	}
	if cmp, ok := semver.Compare(v.Server, since); ok && cmp >= 0 {
		return err
	}
	if !semver.Valid(v.Server) && v.Server != "" {
		return err // a development build: the answer is its own
	}
	return &OldServerError{Server: c.serverURL(), Version: v.Server, Feature: feature, Since: since, Err: err}
}

// SupportsFeed tells whether the server lists all folders at once (folder=*). A server that
// names no release version (a development build) is trusted; an older or unreachable one is not,
// so the caller falls back to per-folder requests, which report a network error themselves.
func (c *Client) SupportsFeed(ctx context.Context) bool {
	v, err := c.info(ctx)
	if err != nil {
		return false
	}
	cmp, ok := semver.Compare(v.Server, FeedSince)
	return !ok || cmp >= 0
}
