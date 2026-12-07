package accounts

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

const (
	// WatchWait is how long one watch request waits on the server for a letter.
	WatchWait = 25 * time.Second
	// minRetry and maxRetry bound the pause before a watch asks again after a failure.
	minRetry = time.Second
	maxRetry = 30 * time.Second
)

// Batch is the new letters of one account, oldest first, or the error that stopped its watch.
type Batch struct {
	Account string
	Headers []Header
	Err     error
}

// Follow watches one account until ctx ends, sending every batch of new letters to out. opts is
// where it starts (FromNow, or After); each request waits opts.Timeout, WatchWait when zero.
// Network and server failures are retried with a growing pause, from where the watch stopped;
// an answer that asking again cannot change (a refused token, an old server, a bad filter) is
// sent as the last batch.
func Follow(ctx context.Context, e Entry, opts client.WatchOptions, out chan<- Batch) {
	if opts.Timeout == 0 {
		opts.Timeout = WatchWait
	}
	retry := minRetry
	for ctx.Err() == nil {
		res, err := e.Client.Watch(ctx, opts)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil && Permanent(err):
			send(ctx, out, Batch{Account: e.Account.Name, Err: err})
			return
		case err != nil:
			if !pause(ctx, retry) {
				return
			}
			retry = min(2*retry, maxRetry)
			continue
		}
		retry = minRetry
		opts.After, opts.FromNow = res.Next, false
		if len(res.Messages) > 0 && !send(ctx, out, Batch{Account: e.Account.Name, Headers: Tag(e.Account, res.Messages)}) {
			return
		}
	}
}

// Permanent tells whether a failed watch would fail the same way if asked again: an old server,
// a refused token or a bad request (a bad folder, an unknown sender: 422). Anything else, a 404 or 408
// from a proxy during a rollout included, is worth another try.
func Permanent(err error) bool {
	var old *client.OldServerError
	if errors.As(err, &old) {
		return true
	}
	var ae *client.APIError
	if !errors.As(err, &ae) {
		return false
	}
	switch ae.Status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

func send(ctx context.Context, out chan<- Batch, b Batch) bool {
	select {
	case out <- b:
		return true
	case <-ctx.Done():
		return false
	}
}

func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Outcome is one account's answer to WatchFirst; Result.Next is where its cursor stands now.
type Outcome struct {
	Account string
	Team    string
	Result  api.WatchResult
	Err     error
}

// WatchFirst runs one watch on each of entries at once, with the options start gives each, and
// returns as soon as one of them answers with letters, or when all have answered. The watches
// still waiting are then cancelled; an answer that came in meanwhile is returned too, a cancelled
// one comes back with its error. Nothing is lost as long as every entry starts from a cursor
// (After): a cancelled watch leaves it where it was. One starting FromNow has no such cursor.
func WatchFirst(ctx context.Context, entries []Entry, start func(Entry) client.WatchOptions) []Outcome {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers := make(chan Outcome, len(entries))
	var wg sync.WaitGroup
	for _, e := range entries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := e.Client.Watch(ctx, start(e))
			answers <- Outcome{Account: e.Account.Name, Team: e.Account.Team, Result: res, Err: err}
		}()
	}
	var out []Outcome
	for range entries {
		o := <-answers
		out = append(out, o)
		if o.Err == nil && len(o.Result.Messages) > 0 {
			break
		}
	}
	cancel()
	wg.Wait()
	for len(answers) > 0 {
		out = append(out, <-answers)
	}
	return out
}
