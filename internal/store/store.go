// Package store defines the storage contract of the tamx server.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/shidoh/tamx/internal/model"
)

// Limits on filing rules. All rules of a recipient are loaded and evaluated inside the send
// transaction, so an unbounded set slows every writer. They apply to adding only: rules stored
// above a limit keep loading, working and being removable.
const (
	MaxRulesPerUser     = 100
	MaxRuleSubjectRunes = 300
)

var (
	// ErrNotFound means the requested user, group or membership does not exist.
	ErrNotFound = errors.New("not_found")
	// ErrConflict means the change clashes with what is stored: a name already taken (users and
	// groups share one namespace), or no room for one more rule.
	ErrConflict = errors.New("conflict")
	// ErrUnauthorized means the token matches no user.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrBadRule means a filing rule is malformed (for example, its condition is empty).
	ErrBadRule = errors.New("bad_rule")
	// ErrLastAdmin means the change would leave the server without an enabled administrator.
	ErrLastAdmin = errors.New("last_admin")
)

// User is an authenticated team member.
type User struct {
	ID    int64
	Name  string
	Admin bool
	// TokenStamp is a fingerprint of the user's current token, neither the token nor its stored
	// hash; it changes when the token is replaced. UserByToken and UserByID fill it.
	TokenStamp string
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
	// UserByID finds an enabled, not deleted user; a disabled or deleted one is ErrNotFound.
	// Its TokenStamp tells whether the token has been replaced since a sign-in.
	UserByID(ctx context.Context, id int64) (User, error)
	ListUsers(ctx context.Context) ([]UserInfo, error)
	SetDisabled(ctx context.Context, actor int64, name string, disabled bool) error
	SetAdmin(ctx context.Context, actor int64, name string, admin bool) error
	// DeleteUser deletes a user for good: his token, endpoints, rules, copies of letters and group
	// roles go, the letters he sent stay under his name, and the name stays taken. Deleting the
	// actor himself is ErrForbidden, the last enabled administrator ErrLastAdmin.
	DeleteUser(ctx context.Context, actor int64, name string) error
	CreateGroup(ctx context.Context, actor int64, name string) error
	DeleteGroup(ctx context.Context, actor int64, name string) error
	SetGroupOpen(ctx context.Context, actor int64, name string, open bool) error
	// SetGroupPost sets who may write to the group; an unknown mode is model.ErrBadPostMode.
	SetGroupPost(ctx context.Context, actor int64, name string, mode model.PostMode) error
	// SetGroupMembersHidden hides the group's member list from people outside it, or shows it again.
	SetGroupMembersHidden(ctx context.Context, actor int64, name string, hidden bool) error
	// CloseThread marks the thread of letter id closed for everyone in it; only someone in the
	// thread (who sent or got a letter of it) or an administrator may, others get ErrNotFound.
	CloseThread(ctx context.Context, actor User, id int64, note string) error
	// ReopenThread undoes CloseThread, on the same terms.
	ReopenThread(ctx context.Context, actor User, id int64) error
	// ThreadClosure says how a thread was closed, nil when it is open. It does not check who
	// asks: the caller shows it only with a letter of the thread the user may read.
	ThreadClosure(ctx context.Context, threadID int64) (*Closure, error)
	// TakeThread makes actor (at endpoint, "" for none) the holder of the thread of letter id,
	// for someone in the thread or an administrator (others get ErrNotFound). A thread another
	// holder has is a *TakenError unless force, which takes it over; the holder may take it again.
	TakeThread(ctx context.Context, actor User, endpoint string, id int64, note string, force bool) (Claim, error)
	// DropThread releases the thread of letter id: by its holder or an administrator, others get
	// ErrForbidden. A free thread stays free.
	DropThread(ctx context.Context, actor User, id int64) error
	// ThreadClaim says who holds a thread, nil when nobody does; like ThreadClosure it does not check who asks.
	ThreadClaim(ctx context.Context, threadID int64) (*Claim, error)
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
	// ListMessagesCounted lists as ListMessages does and counts what it would list without Limit
	// and BeforeID, and the unread among it, from one read of the store: they cannot disagree.
	ListMessagesCounted(ctx context.Context, userID int64, q ListQuery) (hs []Header, total, unread int, err error)
	// LastMessageID is the newest letter id on the server, 0 when there is none: a watch that
	// starts "now" reports the letters after it.
	LastMessageID(ctx context.Context) (int64, error)
	GetMessage(ctx context.Context, userID, id int64) (model.Message, error)
	MarkRead(ctx context.Context, userID, id int64) error
	// Move files the user's copies of the selected letters into folder and returns their
	// numbers, ascending; a listed id the user has no copy of fails the whole move.
	Move(ctx context.Context, userID int64, sel Selection, folder string) (moved []int64, err error)
	// DeleteMessages deletes the actor's own copies of the selected letters, or with everyone the
	// letters themselves for everyone. Own copies: only of letters naming the actor; a listed
	// group-only letter is ErrGroupLetter. Everyone: administrators any letter; a manager a letter
	// they sent or received that was written only to groups they manage (created before the letter)
	// and to themselves. A listed letter the actor may not delete is ErrForbidden.
	DeleteMessages(ctx context.Context, actor User, sel Selection, everyone bool) (DeleteResult, error)
	ListRules(ctx context.Context, userID int64) ([]model.Rule, error)
	AddRule(ctx context.Context, userID int64, r model.Rule) (model.Rule, error)
	DeleteRule(ctx context.Context, userID, id int64) error
	GroupsOf(ctx context.Context, userName string) ([]string, error)
	HasAttachmentAccess(ctx context.Context, userID int64, sha string) (bool, error)
	// ClaimBlobUpload records that the user uploaded the blob sha of size bytes. A new upload
	// that would take his uploads not yet sent in a letter past limits.MaxPending is refused
	// with *TooManyUploadsError, one that would take his storage past limits.MaxStorage with
	// *StorageQuotaError; a refused upload is recorded nowhere. An upload he already has is
	// always accepted.
	ClaimBlobUpload(ctx context.Context, userID int64, sha string, size int64, limits UploadLimits) error
	// StorageUsed is the bytes the user holds: distinct attachments of his existing letters
	// plus his uploads not sent yet.
	StorageUsed(ctx context.Context, userID int64) (int64, error)
	// CanAttach reports whether the user uploaded the blob sha or has access to it through a letter.
	CanAttach(ctx context.Context, userID int64, sha string) (bool, error)
	// TouchEndpoint records a visit from the endpoint. A new endpoint beyond the per-user cap
	// replaces the one seen least recently, which is returned as evicted.
	TouchEndpoint(ctx context.Context, userID int64, endpoint string) (evicted string, err error)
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
	Name string
	Open bool
	Post model.PostMode
	// MembersHidden keeps the member list to the group's members, its managers and administrators.
	MembersHidden bool
	Managers      []string
	Members       []string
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
