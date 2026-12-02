package tui

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// fakeMailbox answers Me with me (or meErr); with hang, Me waits for its context to end.
// List records its options and answers from lists (by folder), unread counts from unread
// (by folder), or listErr; countErr fails the count of one folder. Rules answers rules.
// Every other call returns zero values.
type fakeMailbox struct {
	me       api.Me
	meErr    error
	hang     bool
	rules    api.RuleList
	lists    map[string]api.MessageList
	unread   map[string]int
	listErr  error
	countErr map[string]error
	// oldServer makes SupportsFeed answer false; feedChecks counts its calls.
	oldServer  bool
	feedChecks int

	mu    sync.Mutex
	calls []client.ListOptions
}

func (f *fakeMailbox) Me(ctx context.Context) (api.Me, error) {
	if f.hang {
		<-ctx.Done()
		return api.Me{}, ctx.Err()
	}
	return f.me, f.meErr
}

func (f *fakeMailbox) List(_ context.Context, o client.ListOptions) (api.MessageList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, o)
	if f.listErr != nil {
		return api.MessageList{}, f.listErr
	}
	if o.Unread {
		if err := f.countErr[o.Folder]; err != nil {
			return api.MessageList{}, err
		}
		return api.MessageList{Unread: f.unread[o.Folder]}, nil
	}
	return f.lists[o.Folder], nil
}

// listCalls returns the List calls made since the last call to it.
func (f *fakeMailbox) listCalls() []client.ListOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

// set changes the answers of List under the lock, for a test between two polls.
func (f *fakeMailbox) set(fn func(*fakeMailbox)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeMailbox) Get(context.Context, int64) (api.Message, error) { return api.Message{}, nil }
func (f *fakeMailbox) MarkRead(context.Context, int64) error           { return nil }

func (f *fakeMailbox) Move(context.Context, []int64, []api.IDRange, string) (api.MoveResult, error) {
	return api.MoveResult{}, nil
}

func (f *fakeMailbox) Delete(context.Context, api.DeleteRequest) (api.DeleteResult, error) {
	return api.DeleteResult{}, nil
}

func (f *fakeMailbox) Rules(context.Context) (api.RuleList, error)             { return f.rules, nil }
func (f *fakeMailbox) AddRule(_ context.Context, r api.Rule) (api.Rule, error) { return r, nil }
func (f *fakeMailbox) Directory(context.Context) (api.Directory, error)        { return api.Directory{}, nil }
func (f *fakeMailbox) Version(context.Context) (api.VersionInfo, error) {
	return api.VersionInfo{}, nil
}

func (f *fakeMailbox) UploadFile(context.Context, string, int64) (api.AttachmentRef, error) {
	return api.AttachmentRef{}, nil
}

func (f *fakeMailbox) SendRetry(context.Context, time.Duration, api.SendRequest) (api.MessageRef, error) {
	return api.MessageRef{}, nil
}

func (f *fakeMailbox) Download(context.Context, string, int64, io.Writer) error { return nil }
func (f *fakeMailbox) SupportsFeed(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feedChecks++
	return !f.oldServer
}

var _ Mailbox = (*fakeMailbox)(nil)
