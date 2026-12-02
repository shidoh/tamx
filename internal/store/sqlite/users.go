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

// nameFree fails with ErrConflict naming who holds name, a user or a group (they share one namespace).
// A deleted user keeps his name, so nobody can pose as the sender of his letters.
func nameFree(ctx context.Context, tx *sql.Tx, name string) error {
	var users, deleted, groups int
	err := tx.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM users WHERE name=? AND deleted_at IS NULL),
		        (SELECT COUNT(*) FROM users WHERE name=? AND deleted_at IS NOT NULL),
		        (SELECT COUNT(*) FROM groups WHERE name=?)`,
		name, name, name).Scan(&users, &deleted, &groups)
	switch {
	case err != nil:
		return err
	case deleted > 0:
		return fmt.Errorf("%w: name %s belonged to a deleted user; choose another name", store.ErrConflict, name)
	case users > 0:
		return fmt.Errorf("%w: name %s is already taken by a user", store.ErrConflict, name)
	case groups > 0:
		return fmt.Errorf("%w: name %s is already taken by a group", store.ErrConflict, name)
	}
	return nil
}

// CreateUser adds a user and returns their plaintext token (shown once).
func (d *DB) CreateUser(ctx context.Context, actor int64, name string, admin bool) (string, error) {
	if err := model.ValidateName(name); err != nil {
		return "", err
	}
	token, hash, err := newToken()
	if err != nil {
		return "", err
	}
	err = d.inTx(ctx, func(tx *sql.Tx) error {
		if err := nameFree(ctx, tx, name); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO users(name, is_admin, token_hash, created_at) VALUES (?,?,?,?)`,
			name, admin, hash, time.Now().UTC().Format(time.RFC3339))
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, actor, "user.create", name, fmt.Sprintf("admin=%t", admin))
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// RotateToken replaces the user's token; the old one stops working.
func (d *DB) RotateToken(ctx context.Context, actor int64, name string) (string, error) {
	token, hash, err := newToken()
	if err != nil {
		return "", err
	}
	err = d.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE users SET token_hash=? WHERE name=? AND deleted_at IS NULL`, hash, name)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: user %s", store.ErrNotFound, name)
		}
		return writeAudit(ctx, tx, actor, "user.token", name, "")
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// tokenStampBytes is how much of the SHA-256 over the stored token hash makes a token stamp.
const tokenStampBytes = 16

// tokenStamp derives User.TokenStamp from the stored token hash: enough to notice a new token,
// useless for signing in.
func tokenStamp(tokenHash string) string {
	sum := sha256.Sum256([]byte(tokenHash))
	return hex.EncodeToString(sum[:tokenStampBytes])
}

// UserByToken finds the enabled user owning the token.
func (d *DB) UserByToken(ctx context.Context, token string) (store.User, error) {
	var u store.User
	hash := hashToken(token)
	err := d.sql.QueryRowContext(ctx,
		`SELECT id, name, is_admin FROM users WHERE token_hash=? AND disabled=0`, hash).
		Scan(&u.ID, &u.Name, &u.Admin)
	if errors.Is(err, sql.ErrNoRows) {
		return store.User{}, store.ErrUnauthorized
	}
	if err != nil {
		return store.User{}, err
	}
	u.TokenStamp = tokenStamp(hash)
	return u, nil
}

// UserByID finds the enabled, not deleted user with the id; anyone else is ErrNotFound.
func (d *DB) UserByID(ctx context.Context, id int64) (store.User, error) {
	var (
		u    store.User
		hash string
	)
	err := d.sql.QueryRowContext(ctx,
		`SELECT id, name, is_admin, token_hash FROM users WHERE id=? AND disabled=0 AND deleted_at IS NULL`, id).
		Scan(&u.ID, &u.Name, &u.Admin, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return store.User{}, fmt.Errorf("%w: user %d", store.ErrNotFound, id)
	}
	if err != nil {
		return store.User{}, err
	}
	u.TokenStamp = tokenStamp(hash)
	return u, nil
}

// ListUsers lists every user, disabled ones included and deleted ones not, with their endpoints, sorted by name.
func (d *DB) ListUsers(ctx context.Context) ([]store.UserInfo, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT u.name, u.is_admin, u.disabled, e.name, e.last_seen
		 FROM users u LEFT JOIN endpoints e ON e.user_id=u.id
		 WHERE u.deleted_at IS NULL ORDER BY u.name, e.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.UserInfo{}
	for rows.Next() {
		var (
			u        store.UserInfo
			ep, seen sql.NullString
		)
		if err := rows.Scan(&u.Name, &u.Admin, &u.Disabled, &ep, &seen); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].Name != u.Name {
			out = append(out, u)
		}
		if ep.Valid {
			t, err := time.Parse(time.RFC3339, seen.String)
			if err != nil {
				return nil, fmt.Errorf("endpoint %s of %s: %w", ep.String, u.Name, err)
			}
			last := &out[len(out)-1]
			last.Endpoints = append(last.Endpoints, store.EndpointSeen{Name: ep.String, LastSeen: t})
		}
	}
	return out, rows.Err()
}

// SetDisabled disables or enables a user. Disabling the last enabled administrator is ErrLastAdmin.
func (d *DB) SetDisabled(ctx context.Context, actor int64, name string, disabled bool) error {
	action := "user.enable"
	if disabled {
		action = "user.disable"
	}
	return d.changeUser(ctx, actor, name, action, `UPDATE users SET disabled=? WHERE name=?`, disabled)
}

// SetAdmin grants or revokes administrator rights. Revoking them from the last enabled administrator is ErrLastAdmin.
func (d *DB) SetAdmin(ctx context.Context, actor int64, name string, admin bool) error {
	action := "user.unadmin"
	if admin {
		action = "user.admin"
	}
	return d.changeUser(ctx, actor, name, action, `UPDATE users SET is_admin=? WHERE name=?`, admin)
}

// changeUser runs update (args: value, name) and keeps at least one enabled administrator.
func (d *DB) changeUser(ctx context.Context, actor int64, name, action, update string, value bool) error {
	return d.inTx(ctx, func(tx *sql.Tx) error {
		var admin, disabled bool
		err := tx.QueryRowContext(ctx, `SELECT is_admin, disabled FROM users WHERE name=? AND deleted_at IS NULL`, name).
			Scan(&admin, &disabled)
		if err != nil {
			return notFound(err, "user "+name)
		}
		if _, err := tx.ExecContext(ctx, update, value, name); err != nil {
			return err
		}
		if admin && !disabled {
			if err := keepAnAdmin(ctx, tx, name); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx, actor, action, name, "")
	})
}

func notFound(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", store.ErrNotFound, what)
	}
	return err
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

// queryer is satisfied by *sql.DB and *sql.Tx, so resolution can run inside a transaction.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// groupMemberIDs lists the enabled members of a group.
func groupMemberIDs(ctx context.Context, q queryer, gid int64) ([]int64, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT m.user_id FROM group_members m JOIN users u ON u.id=m.user_id
		 WHERE m.group_id=? AND u.disabled=0 ORDER BY m.user_id`, gid)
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
