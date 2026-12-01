// Package client is the HTTP client of the tamx REST API (v1).
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shidoh/tamx/internal/api"
)

const apiPrefix = "/api/v1"

// ErrFileTooLarge is returned by UploadFile when the file exceeds the server's attachment limit.
var ErrFileTooLarge = errors.New("file too large")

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
}

// New builds a client; a nil hc means http.DefaultClient. The client never follows
// redirects (see NoRedirect), whatever hc's own CheckRedirect says.
func New(baseURL, token string, hc *http.Client) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/") + apiPrefix, token: token, hc: NoRedirect(hc)}
}

// WithEndpoint returns a copy of the client that names endpoint ("<harness>.<machine>") on every request.
func (c *Client) WithEndpoint(endpoint string) *Client {
	cp := *c
	cp.endpoint = endpoint
	return &cp
}

// ListOptions filters List. Zero values are omitted from the query.
// All shows letters targeted at the user's other endpoints too.
type ListOptions struct {
	All      bool
	Folder   string
	Unread   bool
	Awaiting bool
	From     string
	Limit    int
	BeforeID int64
}

func (o ListOptions) query() url.Values {
	v := url.Values{}
	if o.Folder != "" {
		v.Set("folder", o.Folder)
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
	if o.From != "" {
		v.Set("from", o.From)
	}
	if o.Limit > 0 {
		v.Set("limit", strconv.Itoa(o.Limit))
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
	f, err := os.Open(path)
	if err != nil {
		return api.AttachmentRef{}, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return api.AttachmentRef{}, fmt.Errorf("stat %s: %w", path, err)
	}
	if !st.Mode().IsRegular() {
		return api.AttachmentRef{}, fmt.Errorf("%s is not a regular file", path)
	}
	if maxSize > 0 && st.Size() > maxSize {
		return api.AttachmentRef{}, fmt.Errorf("file %s is %d bytes, limit is %d: %w", path, st.Size(), maxSize, ErrFileTooLarge)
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
	if err := json.NewDecoder(resp.Body).Decode(&ref); err != nil {
		return api.AttachmentRef{}, fmt.Errorf("decode upload answer: %w", err)
	}
	return api.AttachmentRef{Name: filepath.Base(path), SHA256: ref.SHA256, Size: ref.Size}, nil
}

// Download writes the blob with the given sha256 to w.
func (c *Client) Download(ctx context.Context, sha string, w io.Writer) error {
	req, err := c.newRequest(ctx, http.MethodGet, "/blobs/"+url.PathEscape(sha), nil, true)
	if err != nil {
		return err
	}
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := io.Copy(w, resp.Body); err != nil {
		return fmt.Errorf("download %s: %w", sha, err)
	}
	return nil
}

// Send posts a message.
func (c *Client) Send(ctx context.Context, req api.SendRequest) (api.MessageRef, error) {
	var ref api.MessageRef
	if err := c.do(ctx, http.MethodPost, "/messages", req, &ref); err != nil {
		return ref, err
	}
	if ref.ID == 0 || ref.ThreadID == 0 {
		return api.MessageRef{}, fmt.Errorf("POST /messages: protocol error: the server answered without a letter id")
	}
	return ref, nil
}

// List returns message headers matching opts.
func (c *Client) List(ctx context.Context, opts ListOptions) (api.MessageList, error) {
	path := "/messages"
	if q := opts.query().Encode(); q != "" {
		path += "?" + q
	}
	return get[api.MessageList](ctx, c, path)
}

// Get returns a full message.
func (c *Client) Get(ctx context.Context, id int64) (api.Message, error) {
	return get[api.Message](ctx, c, "/messages/"+strconv.FormatInt(id, 10))
}

// MarkRead marks a message as read.
func (c *Client) MarkRead(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodPost, "/messages/"+strconv.FormatInt(id, 10)+"/read", nil, nil)
}

// Move moves messages into a folder.
func (c *Client) Move(ctx context.Context, ids []int64, folder string) error {
	return c.do(ctx, http.MethodPost, "/messages/move", api.MoveRequest{IDs: ids, Folder: folder}, nil)
}

// Rules lists the caller's filing rules.
func (c *Client) Rules(ctx context.Context) (api.RuleList, error) {
	return get[api.RuleList](ctx, c, "/rules")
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
