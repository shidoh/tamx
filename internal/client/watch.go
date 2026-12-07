package client

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/shidoh/tamx/internal/api"
)

// watchSlack is how much longer than the server's wait the client waits for its answer.
const watchSlack = 15 * time.Second

// WatchOptions filters Watch. FromNow starts at the newest letter on the server and ignores
// After; otherwise After is sent as is, so After 0 asks for the backlog. Timeout is how long the
// server waits for a letter; 0 answers at once. The server caps it (50 s).
type WatchOptions struct {
	Folder  string
	From    string
	Unread  bool
	All     bool
	Limit   int
	After   int64
	FromNow bool
	Timeout time.Duration
}

func (o WatchOptions) query() url.Values {
	v := ListOptions{Folder: o.Folder, From: o.From, Unread: o.Unread, All: o.All, Limit: o.Limit}.query()
	if !o.FromNow {
		v.Set("after", strconv.FormatInt(o.After, 10))
	}
	v.Set("timeout", o.Timeout.String())
	return v
}

// Watch waits for letters delivered after the cursor and returns them oldest first, or none
// with TimedOut. Next is the After of the following call. A server older than watch is named
// as such before anything is sent.
func (c *Client) Watch(ctx context.Context, opts WatchOptions) (api.WatchResult, error) {
	if err := c.requireSince(ctx, featureWatch, WatchSince); err != nil {
		return api.WatchResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout+watchSlack)
	defer cancel()
	res, err := get[api.WatchResult](ctx, c, "/messages/watch?"+opts.query().Encode())
	if err != nil {
		return api.WatchResult{}, err
	}
	res.Messages = capList(res.Messages)
	return res, nil
}
