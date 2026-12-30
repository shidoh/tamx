// Package client is the HTTP client of the tamx REST API (v1).
package client

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
)

const apiPrefix = "/api/v1"

// MaxDownload is the most the client downloads for one attachment, whatever a server
// announces: a hostile server controls both the announced size and max_attachment.
const MaxDownload = 1 << 30

// hashRe is a well-formed blob hash: 64 lowercase hex characters.
var hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ErrFileTooLarge is returned by UploadFile when the file exceeds the server's attachment limit.
var ErrFileTooLarge = errors.New("file too large")

// tooLargeError names the attachment, its size and the limit; it is ErrFileTooLarge.
type tooLargeError struct {
	name        string
	size, limit int64
}

func (e *tooLargeError) Error() string {
	return fmt.Sprintf("attachment %s is %d bytes, limit %d", e.name, e.size, e.limit)
}

func (e *tooLargeError) Is(target error) bool { return target == ErrFileTooLarge }

// APIError is a non-2xx answer of the server.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

// Client talks to one tamx server as one user, optionally from a named endpoint.
type Client struct {
	base     string
	token    string
	endpoint string
	hc       *http.Client
	limits   *serverLimits // shared by copies from WithEndpoint
}

// serverLimits caches the server's /version answer.
type serverLimits struct {
	mu    sync.Mutex
	known bool
	info  api.VersionInfo
}

// New builds a client; a nil hc means http.DefaultClient. The client never follows
// redirects (see NoRedirect), whatever hc's own CheckRedirect says.
func New(baseURL, token string, hc *http.Client) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/") + apiPrefix, token: token, hc: NoRedirect(hc), limits: &serverLimits{}}
}

// WithEndpoint returns a copy of the client that names endpoint ("<harness>.<machine>") on every request.
func (c *Client) WithEndpoint(endpoint string) *Client {
	cp := *c
	cp.endpoint = endpoint
	return &cp
}

// ListOptions filters List. Zero values are omitted from the query.
// All shows letters targeted at the user's other endpoints too. Awaiting lists the requests the
// user sent that nobody has answered, Owed those other people sent the user; each covers its
// folders whatever Folder says, and a caller sets one of them at most.
type ListOptions struct {
	All      bool
	Folder   string
	Unread   bool
	Awaiting bool
	Owed     bool
	From     string
	Limit    int
	BeforeID int64
	Thread   int64
	// Search keeps letters whose subject or body contains every word, case ignored.
	Search string
	// Open leaves out letters of closed threads.
	Open bool
}

func (o ListOptions) query() url.Values {
	v := url.Values{}
	if o.Folder != "" {
		v.Set("folder", o.Folder)
	}
	if o.Search != "" {
		v.Set("q", o.Search)
	}
	if o.Open {
		v.Set("open", "true")
	}
	if o.Unread {
		v.Set("unread", "true")
	}
	if o.All {
		v.Set("all", "true")
	}
	if o.Awaiting {
		v.Set("view", "awaiting")
	}
	if o.Owed {
		v.Set("view", "owed")
	}
	if o.From != "" {
		v.Set("from", o.From)
	}
	if o.Limit > 0 {
		v.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Thread > 0 {
		v.Set("thread", strconv.FormatInt(o.Thread, 10))
	}
	if o.BeforeID > 0 {
		v.Set("before", strconv.FormatInt(o.BeforeID, 10))
	}
	return v
}

// Version asks the server for its API version and limits; it needs no token.
func (c *Client) Version(ctx context.Context) (api.VersionInfo, error) {
	var v api.VersionInfo
	err := c.doAuth(ctx, http.MethodGet, "/version", nil, &v, false)
	return v, err
}

// Me returns the calling user.
func (c *Client) Me(ctx context.Context) (api.Me, error) { return get[api.Me](ctx, c, "/me") }

// Directory returns all users and groups.
func (c *Client) Directory(ctx context.Context) (api.Directory, error) {
	return get[api.Directory](ctx, c, "/directory")
}

// UploadFile streams the file to the blob store. It refuses files over maxSize before any request.
func (c *Client) UploadFile(ctx context.Context, path string, maxSize int64) (api.AttachmentRef, error) {
	return c.UploadFileChecked(ctx, path, maxSize, nil)
}

// UploadFileChecked is UploadFile for a file a guard has checked: a non-nil checked is the
// info the guard saw, and the opened file must be that same file, so swapping it between
// the check and the open is refused.
func (c *Client) UploadFileChecked(ctx context.Context, path string, maxSize int64, checked os.FileInfo) (api.AttachmentRef, error) {
	f, err := os.Open(path)
	if err != nil {
		return api.AttachmentRef{}, err // *PathError already names the file
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return api.AttachmentRef{}, fmt.Errorf("stat %s: %w", path, err)
	}
	if checked != nil && !os.SameFile(checked, st) {
		return api.AttachmentRef{}, fmt.Errorf("%s changed after it was checked; not sent", path)
	}
	if !st.Mode().IsRegular() {
		return api.AttachmentRef{}, fmt.Errorf("%s is not a regular file", path)
	}
	if maxSize > 0 && st.Size() > maxSize {
		return api.AttachmentRef{}, &tooLargeError{name: filepath.Base(path), size: st.Size(), limit: maxSize}
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/blobs", f, true)
	if err != nil {
		return api.AttachmentRef{}, err
	}
	req.ContentLength = st.Size()
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.send(req)
	if err != nil {
		return api.AttachmentRef{}, err
	}
	defer resp.Body.Close()
	var ref api.BlobRef
	if err := decodeJSON(resp.Body, &ref, "upload"); err != nil {
		return api.AttachmentRef{}, err
	}
	return api.AttachmentRef{Name: filepath.Base(path), SHA256: ref.SHA256, Size: ref.Size}, nil
}

// Download writes the blob with the given sha256 to w. size is the size the letter announced:
// a size over the server's attachment limit is refused, and the download fails if the server
// sends more than size bytes, so a hostile server cannot fill the disk.
func (c *Client) Download(ctx context.Context, sha string, size int64, w io.Writer) error {
	if !hashRe.MatchString(sha) {
		return errors.New("download: protocol error: the server sent a malformed attachment hash")
	}
	if size < 0 {
		return fmt.Errorf("download %s: negative size %d", sha, size)
	}
	limit, err := c.maxAttachment(ctx)
	if err != nil {
		return fmt.Errorf("download %s: %w", sha, err)
	}
	if limit > 0 && size > limit {
		return fmt.Errorf("download %s: announced size %d is over the server limit %d", sha, size, limit)
	}
	if size > MaxDownload {
		return fmt.Errorf("download %s: announced size %d is over the client limit %d", sha, size, MaxDownload)
	}
	req, err := c.newRequest(ctx, http.MethodGet, "/blobs/"+url.PathEscape(sha), nil, true)
	if err != nil {
		return err
	}
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	n, err := io.Copy(w, io.LimitReader(resp.Body, size))
	if err != nil {
		return fmt.Errorf("download %s: %w", sha, err)
	}
	if n < size {
		return fmt.Errorf("download %s: got %d of %d bytes", sha, n, size)
	}
	if extra, _ := io.ReadFull(resp.Body, make([]byte, 1)); extra > 0 {
		return fmt.Errorf("download %s: server sent more than the announced %d bytes", sha, size)
	}
	return nil
}

// maxAttachment asks the server for its attachment limit once per client (and its copies).
func (c *Client) maxAttachment(ctx context.Context) (int64, error) {
	v, err := c.info(ctx)
	return v.MaxAttachment, err
}

// info asks the server for its /version answer once per client (and its copies).
func (c *Client) info(ctx context.Context) (api.VersionInfo, error) {
	c.limits.mu.Lock()
	defer c.limits.mu.Unlock()
	if c.limits.known {
		return c.limits.info, nil
	}
	v, err := c.Version(ctx)
	if err != nil {
		return api.VersionInfo{}, err
	}
	c.limits.info, c.limits.known = v, true
	return v, nil
}

// Send posts a message once, with a fresh idempotency key.
func (c *Client) Send(ctx context.Context, req api.SendRequest) (api.MessageRef, error) {
	key, err := newIdempotencyKey()
	if err != nil {
		return api.MessageRef{}, err
	}
	return c.sendKeyed(ctx, req, key)
}

// SendRetry posts a message with a fresh idempotency key, each attempt limited to timeout.
// If the first attempt ends without an answer (timeout, broken connection), it is retried
// once with the same key: the server returns the letter it may already have stored instead
// of storing a second one. A cancelled ctx is not retried.
func (c *Client) SendRetry(ctx context.Context, timeout time.Duration, req api.SendRequest) (api.MessageRef, error) {
	key, err := newIdempotencyKey()
	if err != nil {
		return api.MessageRef{}, err
	}
	attempt := func() (api.MessageRef, error) {
		actx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return c.sendKeyed(actx, req, key)
	}
	ref, err := attempt()
	if err == nil || !deliveryUnknown(err) || ctx.Err() != nil {
		return ref, unknownNote(err)
	}
	ref, err = attempt()
	return ref, unknownNote(err)
}

// deliveryUnknown reports whether the request may have reached the server without an answer.
func deliveryUnknown(err error) bool {
	var ue *url.Error
	return errors.As(err, &ue)
}

// unknownNote adds what the user needs to know when nobody knows whether a letter went out.
func unknownNote(err error) error {
	if err == nil || !deliveryUnknown(err) {
		return err
	}
	return fmt.Errorf("%w: delivery status unknown; check the Sent folder before sending again", err)
}

// idempotencyKeyBytes is the size of a random send key (32 hex characters).
const idempotencyKeyBytes = 16

func newIdempotencyKey() (string, error) {
	b := make([]byte, idempotencyKeyBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("idempotency key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func (c *Client) sendKeyed(ctx context.Context, req api.SendRequest, key string) (api.MessageRef, error) {
	var ref api.MessageRef
	if err := c.doHeaders(ctx, http.MethodPost, "/messages", req, &ref, map[string]string{api.IdempotencyHeader: key}); err != nil {
		return ref, err
	}
	if ref.ID == 0 || ref.ThreadID == 0 {
		return api.MessageRef{}, fmt.Errorf("POST /messages: protocol error: the server answered without a letter id")
	}
	return ref, nil
}

// List returns message headers matching opts, at most maxListItems of them.
func (c *Client) List(ctx context.Context, opts ListOptions) (api.MessageList, error) {
	if opts.Search != "" {
		if err := c.requireSince(ctx, featureSearch, SearchSince); err != nil {
			return api.MessageList{}, err
		}
	}
	if opts.Owed {
		if err := c.requireSince(ctx, featureOwed, OwedSince); err != nil {
			return api.MessageList{}, err
		}
	}
	path := "/messages"
	if q := opts.query().Encode(); q != "" {
		path += "?" + q
	}
	list, err := get[api.MessageList](ctx, c, path)
	list.Messages = capList(list.Messages)
	return list, err
}

func capList[T any](items []T) []T {
	if len(items) > maxListItems {
		return items[:maxListItems]
	}
	return items
}

// Thread lists the caller's letters of a thread in every folder, sent ones included, oldest
// first: the newest maxThreadLetters of them. Letters of other threads are dropped, so a server
// that ignores the parameter cannot pass its whole mailbox off as the thread.
func (c *Client) Thread(ctx context.Context, threadID int64) ([]api.Header, error) {
	if err := c.requireSince(ctx, featureThread, ThreadSince); err != nil {
		return nil, err
	}
	list, err := c.List(ctx, ListOptions{Folder: model.FolderAll, All: true, Thread: threadID, Limit: maxThreadLetters})
	if err != nil {
		return nil, err
	}
	out := make([]api.Header, 0, len(list.Messages))
	for i := len(list.Messages) - 1; i >= 0; i-- {
		if h := list.Messages[i]; h.ThreadID == threadID {
			out = append(out, h)
		}
	}
	return out, nil
}

// Get returns a full message.
func (c *Client) Get(ctx context.Context, id int64) (api.Message, error) {
	return get[api.Message](ctx, c, "/messages/"+strconv.FormatInt(id, 10))
}

// MarkRead marks a message as read.
func (c *Client) MarkRead(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodPost, "/messages/"+strconv.FormatInt(id, 10)+"/read", nil, nil)
}

// Move files letters into folder: listed ids strictly, ranges leniently (see api.MoveRequest).
// A server older than ranges would ignore them, so ranges are refused for it before sending;
// listed ids work there, and it answers without a list: the result is then empty.
func (c *Client) Move(ctx context.Context, ids []int64, ranges []api.IDRange, folder string) (api.MoveResult, error) {
	if len(ranges) > 0 {
		if err := c.requireSince(ctx, featureRanges, RangesSince); err != nil {
			return api.MoveResult{}, err
		}
	}
	var res api.MoveResult
	err := c.do(ctx, http.MethodPost, "/messages/move", api.MoveRequest{IDs: ids, Ranges: ranges, Folder: folder}, &res)
	return res, err
}

// Delete deletes letters (see api.DeleteRequest); a server older than delete is named as such.
func (c *Client) Delete(ctx context.Context, req api.DeleteRequest) (api.DeleteResult, error) {
	var res api.DeleteResult
	if err := c.do(ctx, http.MethodPost, "/messages/delete", req, &res); err != nil {
		return api.DeleteResult{}, c.explainMissing(ctx, err, featureDelete, DeleteSince)
	}
	return res, nil
}

// Rules lists the caller's filing rules, at most maxListItems of them.
func (c *Client) Rules(ctx context.Context) (api.RuleList, error) {
	list, err := get[api.RuleList](ctx, c, "/rules")
	list.Rules = capList(list.Rules)
	return list, err
}

// AddRule creates a filing rule and returns it as stored.
func (c *Client) AddRule(ctx context.Context, r api.Rule) (api.Rule, error) {
	var saved api.Rule
	err := c.do(ctx, http.MethodPost, "/rules", r, &saved)
	return saved, err
}

// DeleteRule removes a filing rule.
func (c *Client) DeleteRule(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, "/rules/"+strconv.FormatInt(id, 10), nil, nil)
}

// CloseThread closes the thread of letter id for everyone in it, with an optional note on why.
func (c *Client) CloseThread(ctx context.Context, id int64, note string) error {
	if err := c.requireSince(ctx, featureClose, CloseSince); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/threads/%d/close", id), api.CloseRequest{Note: note}, nil)
}

// ReopenThread opens the thread of letter id again.
func (c *Client) ReopenThread(ctx context.Context, id int64) error {
	if err := c.requireSince(ctx, featureClose, CloseSince); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/threads/%d/reopen", id), nil, nil)
}

// TakeThread makes the caller, at its endpoint, the holder of the thread of letter id; force
// takes it over from another holder. Someone else holding it is an *APIError with code taken.
func (c *Client) TakeThread(ctx context.Context, id int64, note string, force bool) (api.Claim, error) {
	if err := c.requireSince(ctx, featureTake, TakeSince); err != nil {
		return api.Claim{}, err
	}
	var out api.Claim
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/threads/%d/take", id), api.TakeRequest{Note: note, Force: force}, &out)
	return out, err
}

// DropThread releases the thread of letter id.
func (c *Client) DropThread(ctx context.Context, id int64) error {
	if err := c.requireSince(ctx, featureTake, TakeSince); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/threads/%d/drop", id), nil, nil)
}
