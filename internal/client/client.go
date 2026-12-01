// Package client is the HTTP client of the tamx REST API (v1).
package client

import (
	"bytes"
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

// New builds a client; a nil hc means http.DefaultClient.
func New(baseURL, token string, hc *http.Client) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{base: strings.TrimRight(baseURL, "/") + apiPrefix, token: token, hc: hc}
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

// newRequest builds a request with the version and auth headers.
func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader, auth bool) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set(api.VersionHeader, strconv.Itoa(api.Version))
	if c.endpoint != "" {
		req.Header.Set(api.EndpointHeader, c.endpoint)
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

// send executes req and turns a non-2xx answer into *APIError. The caller closes the body on success.
func (c *Client) send(req *http.Request) (*http.Response, error) {
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, err)
	}
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, decodeError(resp)
}

func decodeError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var eb api.ErrorBody
	if json.Unmarshal(raw, &eb) == nil && eb.Error.Code != "" {
		return &APIError{Status: resp.StatusCode, Code: eb.Error.Code, Message: eb.Error.Message}
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return &APIError{Status: resp.StatusCode, Code: "http_" + strconv.Itoa(resp.StatusCode), Message: msg}
}

// do sends an optional JSON body and decodes an optional JSON answer.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	return c.doAuth(ctx, method, path, in, out, true)
}

func (c *Client) doAuth(ctx context.Context, method, path string, in, out any, auth bool) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := c.newRequest(ctx, method, path, body, auth)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode %s %s answer: %w", method, path, err)
	}
	return nil
}

func get[T any](ctx context.Context, c *Client, path string) (T, error) {
	var v T
	err := c.do(ctx, http.MethodGet, path, nil, &v)
	return v, err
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
	err := c.do(ctx, http.MethodPost, "/messages", req, &ref)
	return ref, err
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

// AdminCreateUser creates a user and returns its token.
func (c *Client) AdminCreateUser(ctx context.Context, name string, admin bool) (string, error) {
	var tr api.TokenResponse
	err := c.do(ctx, http.MethodPost, "/admin/users", api.CreateUserRequest{Name: name, Admin: admin}, &tr)
	return tr.Token, err
}

// AdminRotateToken issues a new token for a user.
func (c *Client) AdminRotateToken(ctx context.Context, name string) (string, error) {
	var tr api.TokenResponse
	err := c.do(ctx, http.MethodPost, "/admin/users/"+url.PathEscape(name)+"/token", nil, &tr)
	return tr.Token, err
}

// AdminCreateGroup creates a group.
func (c *Client) AdminCreateGroup(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/admin/groups", api.CreateGroupRequest{Name: name}, nil)
}

// AdminAddMember adds a user to a group.
func (c *Client) AdminAddMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodPost, memberPath(group, user), nil, nil)
}

// AdminRemoveMember removes a user from a group.
func (c *Client) AdminRemoveMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodDelete, memberPath(group, user), nil, nil)
}

func memberPath(group, user string) string {
	return "/admin/groups/" + url.PathEscape(group) + "/members/" + url.PathEscape(user)
}

// AdminUsers lists every user with rights, state and endpoints.
func (c *Client) AdminUsers(ctx context.Context) ([]api.UserInfo, error) {
	return get[[]api.UserInfo](ctx, c, "/admin/users")
}

// AdminUserAction applies one of disable, enable, admin, unadmin to a user.
func (c *Client) AdminUserAction(ctx context.Context, name, action string) error {
	return c.do(ctx, http.MethodPost, "/admin/users/"+url.PathEscape(name)+"/"+url.PathEscape(action), nil, nil)
}

// AdminDeleteGroup deletes a group with its memberships.
func (c *Client) AdminDeleteGroup(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, groupPath(name), nil, nil)
}

// AdminSetGroupOpen opens or closes a group for self-service joining.
func (c *Client) AdminSetGroupOpen(ctx context.Context, name string, open bool) error {
	return c.do(ctx, http.MethodPost, groupPath(name)+"/open", api.GroupOpenRequest{Open: open}, nil)
}

// AdminAddManager makes a user a manager of a group.
func (c *Client) AdminAddManager(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodPost, groupPath(group)+"/managers/"+url.PathEscape(user), nil, nil)
}

// AdminRemoveManager takes the manager role of a group from a user.
func (c *Client) AdminRemoveManager(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodDelete, groupPath(group)+"/managers/"+url.PathEscape(user), nil, nil)
}

// AdminAudit returns up to limit newest audit entries; 0 means the server default.
func (c *Client) AdminAudit(ctx context.Context, limit int) ([]api.AuditEntry, error) {
	path := "/admin/audit"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return get[[]api.AuditEntry](ctx, c, path)
}

func groupPath(name string) string { return "/admin/groups/" + url.PathEscape(name) }

// Groups lists all groups and whether the caller is a member.
func (c *Client) Groups(ctx context.Context) ([]api.Group, error) {
	return get[[]api.Group](ctx, c, "/groups")
}

// JoinGroup adds the caller to an open group.
func (c *Client) JoinGroup(ctx context.Context, group string) error {
	return c.do(ctx, http.MethodPost, "/groups/"+url.PathEscape(group)+"/join", nil, nil)
}

// LeaveGroup removes the caller from a group.
func (c *Client) LeaveGroup(ctx context.Context, group string) error {
	return c.do(ctx, http.MethodPost, "/groups/"+url.PathEscape(group)+"/leave", nil, nil)
}

// GroupAddMember adds a user to a group the caller manages.
func (c *Client) GroupAddMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodPost, managedMemberPath(group, user), nil, nil)
}

// GroupRemoveMember removes a user from a group the caller manages.
func (c *Client) GroupRemoveMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodDelete, managedMemberPath(group, user), nil, nil)
}

func managedMemberPath(group, user string) string {
	return "/groups/" + url.PathEscape(group) + "/members/" + url.PathEscape(user)
}
