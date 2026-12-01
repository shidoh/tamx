// Package store defines the storage contract of the tamx server.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/shidoh/tamx/internal/model"
)

var (
	// ErrNotFound means the requested user, group or membership does not exist.
	ErrNotFound = errors.New("not_found")
	// ErrConflict means the name is already taken (users and groups share one namespace).
	ErrConflict = errors.New("conflict")
	// ErrUnauthorized means the token matches no user.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrBadRule means a filing rule is malformed (for example, its condition is empty).
	ErrBadRule = errors.New("bad_rule")
	// ErrTooManyEndpoints means the user already has the maximum number of endpoints.
	ErrTooManyEndpoints = errors.New("too_many_endpoints")
	// ErrLastAdmin means the change would leave the server without an enabled administrator.
	ErrLastAdmin = errors.New("last_admin")
)

// User is an authenticated team member.
type User struct {
	ID    int64
	Name  string
	Admin bool
}

// Store is the storage interface.
//
// Methods that change users or groups take the id of the acting user (0 = the system) and
// write an audit entry in the same transaction as the change. They do not check rights:
// the server decides who may call them.
type Store interface {
	CreateUser(ctx context.Context, actor int64, name string, admin bool) (token string, err error)
	RotateToken(ctx context.Context, actor int64, name string) (string, error)
	// UserByToken finds the owner of the token; a disabled user is ErrUnauthorized.
	UserByToken(ctx context.Context, token string) (User, error)
	ListUsers(ctx context.Context) ([]UserInfo, error)
	SetDisabled(ctx context.Context, actor int64, name string, disabled bool) error
	SetAdmin(ctx context.Context, actor int64, name string, admin bool) error
	CreateGroup(ctx context.Context, actor int64, name string) error
	DeleteGroup(ctx context.Context, actor int64, name string) error
	SetGroupOpen(ctx context.Context, actor int64, name string, open bool) error
	AddMember(ctx context.Context, actor int64, group, user string) error
	RemoveMember(ctx context.Context, actor int64, group, user string) error
	AddManager(ctx context.Context, actor int64, group, user string) error
	RemoveManager(ctx context.Context, actor int64, group, user string) error
	Group(ctx context.Context, name string) (Group, error)
	Groups(ctx context.Context) ([]Group, error)
	Audit(ctx context.Context, limit int) ([]AuditEntry, error)
	// Directory lists enabled user names and every group (as Groups does) in one call.
	Directory(ctx context.Context) (users []string, groups []Group, err error)
	CreateMessage(ctx context.Context, m NewMessage, route Router) (model.Message, error)
	ListMessages(ctx context.Context, userID int64, q ListQuery) ([]Header, error)
	GetMessage(ctx context.Context, userID, id int64) (model.Message, error)
	MarkRead(ctx context.Context, userID, id int64) error
	Move(ctx context.Context, userID int64, ids []int64, folder string) error
	ListRules(ctx context.Context, userID int64) ([]model.Rule, error)
	AddRule(ctx context.Context, userID int64, r model.Rule) (model.Rule, error)
	DeleteRule(ctx context.Context, userID, id int64) error
	RulesFor(ctx context.Context, userID int64) ([]model.Rule, error)
	GroupsOf(ctx context.Context, userName string) ([]string, error)
	HasAttachmentAccess(ctx context.Context, userID int64, sha string) (bool, error)
	// RecordBlobUpload remembers that the user uploaded the blob sha.
	RecordBlobUpload(ctx context.Context, userID int64, sha string) error
	// PendingUploads counts the user's uploads not attached to any letter he sent.
	PendingUploads(ctx context.Context, userID int64) (int, error)
	// CanAttach reports whether the user uploaded the blob sha or has access to it through a letter.
	CanAttach(ctx context.Context, userID int64, sha string) (bool, error)
	// TouchEndpoint records a visit from the endpoint; a new endpoint beyond the per-user cap
	// is ErrTooManyEndpoints.
	TouchEndpoint(ctx context.Context, userID int64, endpoint string) error
	// RemoveEndpoint forgets an endpoint of the user name.
	RemoveEndpoint(ctx context.Context, actor int64, name, endpoint string) error
	Endpoints(ctx context.Context) (byUser map[string][]string, err error)
	// Ping checks that the storage answers queries.
	Ping(ctx context.Context) error
	Close() error
}

// UserInfo is a user as the administrator sees him.
type UserInfo struct {
	Name      string
	Admin     bool
	Disabled  bool
	Endpoints []EndpointSeen
}

// EndpointSeen is an endpoint of a user and when it last called the server.
type EndpointSeen struct {
	Name     string
	LastSeen time.Time
}

// Group is a group with its flag, managers and enabled members, names sorted.
type Group struct {
	Name     string
	Open     bool
	Managers []string
	Members  []string
}

// AuditEntry is one administrative action. Actor is "" for the system.
type AuditEntry struct {
	ID     int64
	Time   time.Time
	Actor  string
	Action string
	Target string
	Detail string
}
