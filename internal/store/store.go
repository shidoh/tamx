// Package store defines the storage contract of the tamx server.
package store

import (
	"context"
	"errors"
)

var (
	// ErrNotFound means the requested user, group or membership does not exist.
	ErrNotFound = errors.New("not_found")
	// ErrConflict means the name is already taken (users and groups share one namespace).
	ErrConflict = errors.New("conflict")
	// ErrUnauthorized means the token matches no user.
	ErrUnauthorized = errors.New("unauthorized")
)

// User is an authenticated team member.
type User struct {
	ID    int64
	Name  string
	Admin bool
}

// Store is the storage interface; later tasks extend it with message methods.
type Store interface {
	CreateUser(ctx context.Context, name string, admin bool) (token string, err error)
	RotateToken(ctx context.Context, name string) (string, error)
	UserByToken(ctx context.Context, token string) (User, error)
	CreateGroup(ctx context.Context, name string) error
	AddMember(ctx context.Context, group, user string) error
	RemoveMember(ctx context.Context, group, user string) error
	Directory(ctx context.Context) (users []string, groups map[string][]string, err error)
	ResolveRecipients(ctx context.Context, names []string) (userIDs []int64, unknown []string, err error)
	Close() error
}
