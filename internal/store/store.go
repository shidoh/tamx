// Package store defines the storage contract of the tamx server.
package store

import (
	"context"
	"errors"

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
)

// User is an authenticated team member.
type User struct {
	ID    int64
	Name  string
	Admin bool
}

// Store is the storage interface; later tasks extend it.
type Store interface {
	CreateUser(ctx context.Context, name string, admin bool) (token string, err error)
	RotateToken(ctx context.Context, name string) (string, error)
	UserByToken(ctx context.Context, token string) (User, error)
	CreateGroup(ctx context.Context, name string) error
	AddMember(ctx context.Context, group, user string) error
	RemoveMember(ctx context.Context, group, user string) error
	Directory(ctx context.Context) (users []string, groups map[string][]string, err error)
	ResolveRecipients(ctx context.Context, names []string) (userIDs []int64, unknown []string, err error)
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
	TouchEndpoint(ctx context.Context, userID int64, endpoint string) error
	Endpoints(ctx context.Context) (byUser map[string][]string, err error)
	Close() error
}
