package tui

import (
	"context"
	"io"
	"path/filepath"
	"sync"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/client"
)

// fakeMailbox answers Me with me (or meErr); with hang, Me waits for its context to end.
// meCalls and rulesCalls count the calls of Me and Rules; rulesErr fails Rules.
// List records its options and answers from lists (by folder), unread counts from unread
// (by folder), or listErr; countErr fails the count of one folder. Rules answers rules.
// Get answers from letters (getErr fails it) and MarkRead succeeds; both record the ids asked.
// Download writes blobs[sha]. Every other call returns zero values.
type fakeMailbox struct {
	me       api.Me
	meErr    error
	hang     bool
	rules    api.RuleList
	rulesErr error

	meCalls, rulesCalls int

	lists    map[string]api.MessageList
	unread   map[string]int
	listErr  error
	countErr map[string]error
	// oldServer makes SupportsFeed answer false; feedChecks counts its calls.
	oldServer  bool
	feedChecks int

	letters map[int64]api.Message
	getErr  error
	blobs   map[string][]byte

	// actErr fails Delete, Move, AddRule, CloseThread and ReopenThread; the calls made are
	// recorded in deletes, moves, added, closes and reopens.
	actErr error
	// deleteErr fails Delete only.
	deleteErr error
	// threads answers Thread by thread id; without it Thread answers threadErr, or an old server.
	threads   map[int64][]api.Header
	threadErr error
	// watches answers Watch in turn and records the options in watchCalls; when they run out,
	// Watch answers as an old server, which ends the watch.
	watches    []watchAnswer
	watchCalls []client.WatchOptions

	// dir answers Directory and version Version. UploadFile answers a ref named after the
	// file (or uploadErr) and SendRetry answers sent (or sendErr); both are recorded in order
	// in sendLog.
	dir       api.Directory
	version   api.VersionInfo
	sent      api.MessageRef
	sendErr   error
	uploadErr error

	mu           sync.Mutex
	calls        []client.ListOptions
	gets, marked []int64
	deletes      []api.DeleteRequest
	moves        []movedTo
	added        []api.Rule
	uploads      []uploaded
	sends        []api.SendRequest
	sendLog      []string
	closes       []threadCall
	reopens      []int64
}

// threadCall is one CloseThread call.
type threadCall struct {
	id   int64
	note string
}

// uploaded is one UploadFile call.
type uploaded struct {
	path    string
	maxSize int64
}

// movedTo is one Move call.
type movedTo struct {
	ids    []int64
	folder string
}

func (f *fakeMailbox) Me(ctx context.Context) (api.Me, error) {
	f.mu.Lock()
	f.meCalls++
	hang, me, err := f.hang, f.me, f.meErr
	f.mu.Unlock()
	if hang {
		<-ctx.Done()
		return api.Me{}, ctx.Err()
	}
	return me, err
}

// counted returns how many times Me and Rules were called so far.
func (f *fakeMailbox) counted() (me, rules int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.meCalls, f.rulesCalls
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
	list := f.lists[o.Folder]
	if o.BeforeID > 0 || (o.Limit > 0 && len(list.Messages) > o.Limit) {
		return olderThan(list, o.BeforeID, o.Limit), nil
	}
	return list, nil
}

// olderThan is a page of list as the server answers before=id (0: no bound) and limit: letters
// below id, at most limit.
func olderThan(list api.MessageList, id int64, limit int) api.MessageList {
	var page []api.Header
	for _, h := range list.Messages {
		if (id <= 0 || h.ID < id) && (limit <= 0 || len(page) < limit) {
			page = append(page, h)
		}
	}
	return api.MessageList{Messages: page, Total: len(page)}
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

func (f *fakeMailbox) Get(_ context.Context, id int64) (api.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets = append(f.gets, id)
	if f.getErr != nil {
		return api.Message{}, f.getErr
	}
	return f.letters[id], nil
}

func (f *fakeMailbox) MarkRead(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.marked = append(f.marked, id)
	return nil
}

// readCalls returns the ids asked of Get and of MarkRead so far.
func (f *fakeMailbox) readCalls() (gets, marked []int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gets, f.marked
}

func (f *fakeMailbox) Move(_ context.Context, ids []int64, _ []api.IDRange, folder string) (api.MoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moves = append(f.moves, movedTo{ids: ids, folder: folder})
	return api.MoveResult{}, f.actErr
}

func (f *fakeMailbox) Delete(_ context.Context, r api.DeleteRequest) (api.DeleteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, r)
	if f.deleteErr != nil {
		return api.DeleteResult{}, f.deleteErr
	}
	return api.DeleteResult{}, f.actErr
}

func (f *fakeMailbox) AddRule(_ context.Context, r api.Rule) (api.Rule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, r)
	return r, f.actErr
}

func (f *fakeMailbox) CloseThread(_ context.Context, id int64, note string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes = append(f.closes, threadCall{id: id, note: note})
	return f.actErr
}

func (f *fakeMailbox) ReopenThread(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reopens = append(f.reopens, id)
	return f.actErr
}

// closeCalls returns the CloseThread calls so far.
func (f *fakeMailbox) closeCalls() []threadCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

// reopenCalls returns the ids ReopenThread was called with so far.
func (f *fakeMailbox) reopenCalls() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reopens
}

// actionCalls returns the deletes, moves and added rules so far.
func (f *fakeMailbox) actionCalls() ([]api.DeleteRequest, []movedTo, []api.Rule) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.deletes, f.moves, f.added
}

func (f *fakeMailbox) Rules(context.Context) (api.RuleList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rulesCalls++
	return f.rules, f.rulesErr
}

func (f *fakeMailbox) Directory(context.Context) (api.Directory, error) { return f.dir, nil }
func (f *fakeMailbox) Version(context.Context) (api.VersionInfo, error) { return f.version, nil }

func (f *fakeMailbox) UploadFile(_ context.Context, path string, maxSize int64) (api.AttachmentRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uploads = append(f.uploads, uploaded{path: path, maxSize: maxSize})
	f.sendLog = append(f.sendLog, "upload "+path)
	if f.uploadErr != nil {
		return api.AttachmentRef{}, f.uploadErr
	}
	return api.AttachmentRef{Name: filepath.Base(path), SHA256: "sha-" + filepath.Base(path)}, nil
}

func (f *fakeMailbox) SendRetry(_ context.Context, _ time.Duration, r api.SendRequest) (api.MessageRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, r)
	f.sendLog = append(f.sendLog, "send")
	return f.sent, f.sendErr
}

// sendCalls returns the uploads, the sends and their order so far.
func (f *fakeMailbox) sendCalls() ([]uploaded, []api.SendRequest, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uploads, f.sends, f.sendLog
}

func (f *fakeMailbox) Download(_ context.Context, sha string, _ int64, w io.Writer) error {
	_, err := w.Write(f.blobs[sha])
	return err
}
func (f *fakeMailbox) Thread(_ context.Context, id int64) ([]api.Header, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if hs, ok := f.threads[id]; ok {
		return hs, nil
	}
	if f.threadErr != nil {
		return nil, f.threadErr
	}
	return nil, &client.OldServerError{Feature: "threads", Since: client.ThreadSince}
}

type watchAnswer struct {
	res api.WatchResult
	err error
}

func (f *fakeMailbox) Watch(_ context.Context, o client.WatchOptions) (api.WatchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watchCalls = append(f.watchCalls, o)
	if len(f.watches) == 0 {
		return api.WatchResult{}, &client.OldServerError{Feature: "watch", Since: client.WatchSince}
	}
	w := f.watches[0]
	f.watches = f.watches[1:]
	return w.res, w.err
}

func (f *fakeMailbox) SupportsFeed(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feedChecks++
	return !f.oldServer
}

var _ Mailbox = (*fakeMailbox)(nil)
