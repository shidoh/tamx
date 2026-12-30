package mcpserver

import (
	"context"
	"time"

	"github.com/shidoh/tamx/internal/accounts"
	"github.com/shidoh/tamx/internal/client"
	"github.com/shidoh/tamx/internal/model"
)

const (
	// baselineGrace is the most an inbox listing waits for the baselines of its accounts.
	baselineGrace = 2 * time.Second
)

// baseline is where an account's server stood just before the first inbox listing: the first
// watch of the account starts there, so what arrives between the two is reported. id and err are
// set before done closes.
type baseline struct {
	done chan struct{}
	id   int64
	err  error
}

// failed tells whether the baseline was asked for in vain.
func (b *baseline) failed() bool {
	select {
	case <-b.done:
		return b.err != nil
	default:
		return false
	}
}

// markBaselines asks the servers of entries that have no baseline yet for their position, and
// waits for the answers no longer than baselineGrace. It is called before a listing: a letter
// may then be both listed and watched, but not missed by both. A failed request is repeated
// by the next listing.
func (t *tools) markBaselines(ctx context.Context, entries []accounts.Entry) {
	pending := make([]*baseline, len(entries))
	for i, e := range entries {
		pending[i] = t.startBaseline(ctx, e)
	}
	grace := time.NewTimer(baselineGrace)
	defer grace.Stop()
	for _, b := range pending {
		select {
		case <-b.done:
		case <-grace.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

// startBaseline returns the baseline of the account, asking its server unless that was done.
func (t *tools) startBaseline(ctx context.Context, e accounts.Entry) *baseline {
	t.mu.Lock()
	defer t.mu.Unlock()
	if b := t.baselines[e.Account.Name]; b != nil && !b.failed() {
		return b
	}
	b := &baseline{done: make(chan struct{})}
	t.baselines[e.Account.Name] = b
	go func() {
		defer close(b.done)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), baselineGrace)
		defer cancel()
		// A watch processed after the listing could skip intervening deliveries.
		// Reserve half the grace period for a snapshot of the newest visible letter
		// across all folders and endpoints if watch is slow or unavailable.
		probe, stop := context.WithTimeout(ctx, baselineGrace/2)
		b.id, b.err = position(probe, e.Client, client.WatchOptions{Folder: model.FolderAll, All: true, Limit: 1})
		stop()
		if b.err != nil {
			list, err := e.Client.List(ctx, client.ListOptions{Folder: model.FolderAll, All: true, Limit: 1})
			b.err = err
			if err == nil && len(list.Messages) > 0 {
				b.id = list.Messages[0].ID
			}
		}
	}()
	return b
}

// startingPoint is where a watch with no cursor yet starts: the account's baseline, or now
// when no inbox listing took one.
func (t *tools) startingPoint(ctx context.Context, e accounts.Entry, base client.WatchOptions) (int64, error) {
	t.mu.Lock()
	b := t.baselines[e.Account.Name]
	t.mu.Unlock()
	if b != nil {
		select {
		case <-b.done:
			if b.err == nil {
				return b.id, nil
			}
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	return position(ctx, e.Client, base)
}

// position asks the server for its newest letter with a watch that does not wait.
func position(ctx context.Context, c *client.Client, opts client.WatchOptions) (int64, error) {
	opts.FromNow, opts.Timeout = true, 0
	res, err := c.Watch(ctx, opts)
	if err != nil {
		return 0, err
	}
	if len(res.Messages) > 0 { // a letter came in just now: the waiting watch reports it
		return res.Messages[0].ID - 1, nil
	}
	return res.Next, nil
}
