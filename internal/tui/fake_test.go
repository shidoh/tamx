package tui

import (
	"context"
	"io"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// fakeMailbox answers Me with me (or meErr); with hang, Me waits for its context to end.
// Every other call returns zero values.
type fakeMailbox struct {
	me    api.Me
	meErr error
	hang  bool
}

func (f *fakeMailbox) Me(ctx context.Context) (api.Me, error) {
	if f.hang {
		<-ctx.Done()
		return api.Me{}, ctx.Err()
	}
	return f.me, f.meErr
}

func (f *fakeMailbox) List(context.Context, client.ListOptions) (api.MessageList, error) {
	return api.MessageList{}, nil
}

func (f *fakeMailbox) Get(context.Context, int64) (api.Message, error) { return api.Message{}, nil }
func (f *fakeMailbox) MarkRead(context.Context, int64) error           { return nil }

func (f *fakeMailbox) Move(context.Context, []int64, []api.IDRange, string) (api.MoveResult, error) {
	return api.MoveResult{}, nil
}

func (f *fakeMailbox) Delete(context.Context, api.DeleteRequest) (api.DeleteResult, error) {
	return api.DeleteResult{}, nil
}

func (f *fakeMailbox) Rules(context.Context) (api.RuleList, error)             { return api.RuleList{}, nil }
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
func (f *fakeMailbox) SupportsFeed(context.Context) bool                        { return true }

var _ Mailbox = (*fakeMailbox)(nil)
