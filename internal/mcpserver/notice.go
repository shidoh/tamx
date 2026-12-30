package mcpserver

import (
	"context"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Option configures the MCP server built by New.
type Option func(*options)

type options struct {
	notice        func() string
	noAttachments bool
	noRules       bool
	mailHint      bool
	hintEvery     time.Duration
}

// WithNotice adds the text notice returns, when not empty, to one tool result per session:
// it tells the agent (and through it the user) that a newer tamx is available.
func WithNotice(notice func() string) Option {
	return func(o *options) { o.notice = notice }
}

// noticeMiddleware appends the notice to the first tool result after it becomes non-empty.
func noticeMiddleware(notice func() string) mcp.Middleware {
	var (
		mu    sync.Mutex
		shown bool
	)
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			r, ok := res.(*mcp.CallToolResult)
			if err != nil || !ok || method != "tools/call" {
				return res, err
			}
			mu.Lock()
			defer mu.Unlock()
			if shown {
				return res, err
			}
			if n := notice(); n != "" {
				shown = true
				r.Content = append(r.Content, &mcp.TextContent{Text: "[tamx] " + n + ". Tell the user; agents run the new version after a restart."})
			}
			return res, err
		}
	}
}
