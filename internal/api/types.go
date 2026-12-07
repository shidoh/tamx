// Package api defines the JSON types of the tamx REST API (v1), shared by server and client.
package api

import "time"

// Version is the REST API version this build speaks.
const Version = 1

// VersionHeader is the request header carrying the client's API version.
const VersionHeader = "X-Tamx-Api"

// ServerVersionHeader is the response header carrying the server's build version, so a
// client can tell its user that a newer tamx is available.
const ServerVersionHeader = "X-Tamx-Server"

// IdempotencyHeader carries a client-chosen key of a send: a repeat of the same send with
// the same key (after a timeout) returns the original letter instead of a second one.
const IdempotencyHeader = "Idempotency-Key"

// EndpointHeader is the request header naming the client's endpoint, "<harness>.<machine>".
const EndpointHeader = "X-Tamx-Endpoint"

// Error codes returned in ErrorBody.Code.
const (
	CodeUnauthorized      = "unauthorized"
	CodeForbidden         = "forbidden"
	CodeConflict          = "conflict"
	CodeNotFound          = "not_found"
	CodeUnknownRecipients = "unknown_recipients"
	CodeTooLarge          = "too_large"
	CodeTooManyUploads    = "too_many_uploads"
	CodeStorageQuota      = "storage_quota_exceeded"
	CodeEmptyLetter       = "empty_letter"
	CodeBadRequest        = "bad_request"
	CodeUnknownTeam       = "unknown_team"
	CodeAPIVersion        = "api_version"
	CodeInternal          = "internal"
	CodeGroupLetter       = "group_letter"
	CodeTooManyWatches    = "too_many_watches"
	CodeTaken             = "taken"
)

// ErrorBody is the payload of every error response: {"error":{"code","message"}}.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail is the code and human-readable text of an error.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// VersionInfo answers GET /api/v1/version.
type VersionInfo struct {
	API           int    `json:"api"`
	Server        string `json:"server"`
	MaxAttachment int64  `json:"max_attachment"`
}

// ClientRelease answers GET /api/v1/client: the tamx binaries this server hands out for
// `tamx self-update`. Each file is served gzip-compressed at /api/v1/client/{os}/{arch};
// Size and SHA256 describe the uncompressed binary.
type ClientRelease struct {
	Version string       `json:"version"`
	Files   []ClientFile `json:"files"`
}

// ClientFile is one binary of a ClientRelease.
type ClientFile struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Me answers GET /api/v1/me.
type Me struct {
	Name  string `json:"name"`
	Team  string `json:"team"`
	Admin bool   `json:"admin"`
}

// Directory answers GET /api/v1/directory. Endpoints lists each user's known endpoints;
// GroupInfo carries each group's open flag and managers (absent from servers before it was added).
type Directory struct {
	Users     []string             `json:"users"`
	Groups    map[string][]string  `json:"groups"`
	Endpoints map[string][]string  `json:"endpoints"`
	GroupInfo map[string]GroupMeta `json:"group_info,omitempty"`
}

// GroupMeta is how a group is run: open to self-service joining, and who manages it.
type GroupMeta struct {
	Open bool `json:"open"`
	// Post says who may write to the group: anyone, members or announce (managers only).
	// Servers before 0.7.0 leave it empty: anyone.
	Post     string   `json:"post,omitempty"`
	Managers []string `json:"managers"`
	// MembersHidden: only the group's members, its managers and administrators see who is in it.
	// To anyone else the member list is empty and HiddenCount says how many members there are.
	MembersHidden bool `json:"members_hidden,omitempty"`
	HiddenCount   int  `json:"hidden_count,omitempty"`
}

// BlobRef answers POST /api/v1/blobs.
type BlobRef struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// AttachmentRef is a file attached to a message. On send only Name and SHA256 are used.
type AttachmentRef struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size,omitempty"`
}

// SendRequest is the body of POST /api/v1/messages.
type SendRequest struct {
	To          []string        `json:"to,omitempty"`
	Subject     string          `json:"subject"`
	Body        string          `json:"body"`
	Kind        string          `json:"kind"`
	Client      string          `json:"client,omitempty"`
	Attachments []AttachmentRef `json:"attachments,omitempty"`
	InReplyTo   *int64          `json:"in_reply_to,omitempty"`
	ReplyAll    bool            `json:"reply_all,omitempty"`
}

// MessageRef answers a successful send. To is who the letter went to, as stored: for a reply,
// the recipients the server derived (absent from servers before 0.5.0).
type MessageRef struct {
	ID       int64    `json:"id"`
	ThreadID int64    `json:"thread_id"`
	To       []string `json:"to,omitempty"`
}

// Header is the list-view summary of a message.
type Header struct {
	ID              int64     `json:"id"`
	ThreadID        int64     `json:"thread_id"`
	InReplyTo       *int64    `json:"in_reply_to,omitempty"` // absent from servers before 0.5.0
	From            string    `json:"from"`
	Subject         string    `json:"subject"`
	Kind            string    `json:"kind"`
	Read            bool      `json:"read"`
	Folder          string    `json:"folder"`
	AttachmentCount int       `json:"attachment_count"`
	CreatedAt       time.Time `json:"created_at"`
	To              []string  `json:"to,omitempty"`       // recipients as the sender wrote them
	Groups          []string  `json:"groups,omitempty"`   // groups among the recipients
	Closed          bool      `json:"closed,omitempty"`   // the letter's thread is closed
	TakenBy         string    `json:"taken_by,omitempty"` // who holds the letter's thread
}

// MessageList answers GET /api/v1/messages.
type MessageList struct {
	Messages []Header `json:"messages"`
	Total    int      `json:"total"`  // letters matching the query, without limit and before
	Unread   int      `json:"unread"` // unread among them
}

// WatchResult answers GET /api/v1/messages/watch: the new letters, oldest first, or none when the
// wait timed out. Next is the after of the following call: the last letter listed, or where the
// watch started when it listed none.
type WatchResult struct {
	Messages []Header `json:"messages"`
	Next     int64    `json:"next"`
	TimedOut bool     `json:"timed_out"`
}

// Message is a full letter.
type Message struct {
	ID          int64           `json:"id"`
	ThreadID    int64           `json:"thread_id"`
	InReplyTo   *int64          `json:"in_reply_to,omitempty"`
	From        string          `json:"from"`
	To          []string        `json:"to"`
	Subject     string          `json:"subject"`
	Body        string          `json:"body"`
	Kind        string          `json:"kind"`
	Client      string          `json:"client"`
	Attachments []AttachmentRef `json:"attachments"`
	CreatedAt   time.Time       `json:"created_at"`
	// Closed says who closed the letter's thread, when and why; absent while it is open.
	Closed *Closure `json:"closed,omitempty"`
	// Taken says who holds the letter's thread; absent while nobody does.
	Taken *Claim `json:"taken,omitempty"`
}

// Claim is who took a thread (name or name+endpoint), when, their note, whom it was taken
// over from, and whether the asker holds it.
type Claim struct {
	By           string    `json:"by"`
	At           time.Time `json:"at"`
	Note         string    `json:"note,omitempty"`
	TookOverFrom string    `json:"took_over_from,omitempty"`
	Mine         bool      `json:"mine,omitempty"`
}

// TakeRequest is the body of POST /api/v1/threads/{id}/take; Force takes it over from its holder.
type TakeRequest struct {
	Note  string `json:"note,omitempty"`
	Force bool   `json:"force,omitempty"`
}

// Closure is how a thread was closed.
type Closure struct {
	By   string    `json:"by"`
	At   time.Time `json:"at"`
	Note string    `json:"note,omitempty"`
}

// CloseRequest is the body of POST /api/v1/threads/{id}/close; id is any letter of the thread.
type CloseRequest struct {
	Note string `json:"note,omitempty"`
}

// IDRange is the letter numbers From..To, both included.
type IDRange struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// MoveRequest is the body of POST /api/v1/messages/move. Listed ids are strict (each must be
// moved or nothing is); ranges move the caller's letters in them and skip other numbers.
type MoveRequest struct {
	IDs    []int64   `json:"ids,omitempty"`
	Ranges []IDRange `json:"ranges,omitempty"`
	Folder string    `json:"folder"`
}

// MoveResult answers POST /api/v1/messages/move: the letters moved, ascending.
type MoveResult struct {
	Moved []int64 `json:"moved"`
}

// DeleteRequest is the body of POST /api/v1/messages/delete; ids and ranges as in MoveRequest.
// Without Everyone it deletes the caller's own copies; with it, the letters for everyone.
type DeleteRequest struct {
	IDs      []int64   `json:"ids,omitempty"`
	Ranges   []IDRange `json:"ranges,omitempty"`
	Everyone bool      `json:"everyone,omitempty"`
}

// DeleteResult answers POST /api/v1/messages/delete: the letters deleted and the group letters
// in the ranges that were left (to be archived), ascending.
type DeleteResult struct {
	Deleted   []int64 `json:"deleted"`
	GroupOnly []int64 `json:"group_only,omitempty"`
}

// Rule is a filing rule. Empty condition fields are not checked; To is "me" or a group name.
type Rule struct {
	ID              int64  `json:"id,omitempty"`
	Position        int    `json:"position,omitempty"`
	From            string `json:"from,omitempty"`
	To              string `json:"to,omitempty"`
	SubjectContains string `json:"subject_contains,omitempty"`
	Kind            string `json:"kind,omitempty"`
	ThreadID        int64  `json:"thread_id,omitempty"`
	Folder          string `json:"folder,omitempty"`
	MarkRead        bool   `json:"mark_read,omitempty"`
	Ignore          bool   `json:"ignore,omitempty"`
}

// RuleList answers GET /api/v1/rules.
type RuleList struct {
	Rules []Rule `json:"rules"`
}

// CreateUserRequest is the body of POST /api/v1/admin/users.
type CreateUserRequest struct {
	Name  string `json:"name"`
	Admin bool   `json:"admin"`
}

// CreateGroupRequest is the body of POST /api/v1/admin/groups.
type CreateGroupRequest struct {
	Name string `json:"name"`
}

// TokenResponse carries a freshly issued token (shown once).
type TokenResponse struct {
	Token string `json:"token"`
}

// Group is an element of the answer of GET /api/v1/groups.
type Group struct {
	Name     string   `json:"name"`
	Open     bool     `json:"open"`
	Post     string   `json:"post,omitempty"`
	Managers []string `json:"managers"`
	Members  []string `json:"members"`
	MeMember bool     `json:"me_member"`
	// MembersHidden and HiddenCount as in GroupMeta.
	MembersHidden bool `json:"members_hidden,omitempty"`
	HiddenCount   int  `json:"hidden_count,omitempty"`
}

// GroupPostRequest is the body of POST /api/v1/admin/groups/{g}/post.
type GroupPostRequest struct {
	Mode string `json:"mode"`
}

// GroupMembersHiddenRequest is the body of POST /api/v1/admin/groups/{g}/members-hidden.
type GroupMembersHiddenRequest struct {
	Hidden bool `json:"hidden"`
}

// GroupOpenRequest is the body of POST /api/v1/admin/groups/{g}/open.
type GroupOpenRequest struct {
	Open bool `json:"open"`
}

// UserInfo is an element of the answer of GET /api/v1/admin/users.
type UserInfo struct {
	Name      string         `json:"name"`
	Admin     bool           `json:"admin"`
	Disabled  bool           `json:"disabled"`
	Endpoints []EndpointSeen `json:"endpoints"`
}

// EndpointSeen is an endpoint of a user and when it last called the server.
type EndpointSeen struct {
	Name     string    `json:"name"`
	LastSeen time.Time `json:"last_seen"`
}

// AuditEntry is an element of the answer of GET /api/v1/admin/audit; Actor is "" for the system.
type AuditEntry struct {
	ID     int64     `json:"id"`
	Time   time.Time `json:"ts"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail"`
}
