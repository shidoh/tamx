package sqlite

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

const tokenBytes = 32

func newToken() (token, hash string, err error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// nameTaken reports whether name exists as a user or a group.
func nameTaken(ctx context.Context, tx *sql.Tx, name string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM users WHERE name=?) + (SELECT COUNT(*) FROM groups WHERE name=?)`,
		name, name).Scan(&n)
	return n > 0, err
}

// CreateUser adds a user and returns their plaintext token (shown once).
func (d *DB) CreateUser(ctx context.Context, name string, admin bool) (string, error) {
	if err := model.ValidateName(name); err != nil {
		return "", err
	}
	token, hash, err := newToken()
	if err != nil {
		return "", err
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	taken, err := nameTaken(ctx, tx, name)
	if err != nil {
		return "", err
	}
	if taken {
		return "", fmt.Errorf("%w: %s", store.ErrConflict, name)
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO users(name, is_admin, token_hash, created_at) VALUES (?,?,?,?)`,
		name, admin, hash, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// RotateToken replaces the user's token; the old one stops working.
func (d *DB) RotateToken(ctx context.Context, name string) (string, error) {
	token, hash, err := newToken()
	if err != nil {
		return "", err
	}
	res, err := d.sql.ExecContext(ctx, `UPDATE users SET token_hash=? WHERE name=?`, hash, name)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", fmt.Errorf("%w: user %s", store.ErrNotFound, name)
	}
	return token, nil
}

// UserByToken finds the user owning the token.
func (d *DB) UserByToken(ctx context.Context, token string) (store.User, error) {
	var u store.User
	err := d.sql.QueryRowContext(ctx,
		`SELECT id, name, is_admin FROM users WHERE token_hash=?`, hashToken(token)).
		Scan(&u.ID, &u.Name, &u.Admin)
	if errors.Is(err, sql.ErrNoRows) {
		return store.User{}, store.ErrUnauthorized
	}
	return u, err
}

// CreateGroup adds a group; the name must be free among users and groups.
func (d *DB) CreateGroup(ctx context.Context, name string) error {
	if err := model.ValidateName(name); err != nil {
		return err
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	taken, err := nameTaken(ctx, tx, name)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%w: %s", store.ErrConflict, name)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO groups(name) VALUES (?)`, name); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) lookupIDs(ctx context.Context, group, user string) (gid, uid int64, err error) {
	if err = d.sql.QueryRowContext(ctx, `SELECT id FROM groups WHERE name=?`, group).Scan(&gid); err != nil {
		return 0, 0, notFound(err, "group "+group)
	}
	if err = d.sql.QueryRowContext(ctx, `SELECT id FROM users WHERE name=?`, user).Scan(&uid); err != nil {
		return 0, 0, notFound(err, "user "+user)
	}
	return gid, uid, nil
}

func notFound(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", store.ErrNotFound, what)
	}
	return err
}

// AddMember adds a user to a group (idempotent).
func (d *DB) AddMember(ctx context.Context, group, user string) error {
	gid, uid, err := d.lookupIDs(ctx, group, user)
	if err != nil {
		return err
	}
	_, err = d.sql.ExecContext(ctx,
		`INSERT OR IGNORE INTO group_members(group_id, user_id) VALUES (?,?)`, gid, uid)
	return err
}

// RemoveMember removes a user from a group.
func (d *DB) RemoveMember(ctx context.Context, group, user string) error {
	gid, uid, err := d.lookupIDs(ctx, group, user)
	if err != nil {
		return err
	}
	res, err := d.sql.ExecContext(ctx,
		`DELETE FROM group_members WHERE group_id=? AND user_id=?`, gid, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: %s is not in %s", store.ErrNotFound, user, group)
	}
	return nil
}

// Directory lists all user names and each group's member names, sorted.
func (d *DB) Directory(ctx context.Context) ([]string, map[string][]string, error) {
	users, err := d.names(ctx, `SELECT name FROM users ORDER BY name`)
	if err != nil {
		return nil, nil, err
	}
	groupNames, err := d.names(ctx, `SELECT name FROM groups ORDER BY name`)
	if err != nil {
		return nil, nil, err
	}
	groups := make(map[string][]string, len(groupNames))
	for _, g := range groupNames {
		groups[g] = []string{}
	}
	rows, err := d.sql.QueryContext(ctx,
		`SELECT g.name, u.name FROM group_members m
		 JOIN groups g ON g.id=m.group_id JOIN users u ON u.id=m.user_id
		 ORDER BY g.name, u.name`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g, u string
		if err := rows.Scan(&g, &u); err != nil {
			return nil, nil, err
		}
		groups[g] = append(groups[g], u)
	}
	return users, groups, rows.Err()
}

func (d *DB) names(ctx context.Context, query string) ([]string, error) {
	rows, err := d.sql.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ResolveRecipients expands users and groups into distinct user IDs (in first-seen order)
// and returns the names that match neither.
func (d *DB) ResolveRecipients(ctx context.Context, names []string) ([]int64, []string, error) {
	return resolveRecipients(ctx, d.sql, names)
}

// queryer is satisfied by *sql.DB and *sql.Tx, so resolution can run inside a transaction.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func resolveRecipients(ctx context.Context, q queryer, names []string) ([]int64, []string, error) {
	var ids []int64
	var unknown []string
	seen := map[int64]bool{}
	add := func(id int64) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, name := range names {
		var uid int64
		err := q.QueryRowContext(ctx, `SELECT id FROM users WHERE name=?`, name).Scan(&uid)
		if err == nil {
			add(uid)
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
		var gid int64
		err = q.QueryRowContext(ctx, `SELECT id FROM groups WHERE name=?`, name).Scan(&gid)
		if errors.Is(err, sql.ErrNoRows) {
			unknown = append(unknown, name)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		members, err := groupMemberIDs(ctx, q, gid)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range members {
			add(id)
		}
	}
	return ids, unknown, nil
}

func groupMemberIDs(ctx context.Context, q queryer, gid int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT user_id FROM group_members WHERE group_id=? ORDER BY user_id`, gid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
