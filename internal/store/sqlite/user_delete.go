package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/shidoh/tamx/internal/store"
)

// userData lists what a deleted user leaves behind that belongs to him alone, by user_id.
var userData = []string{
	"endpoints", "rules", "deliveries", "group_members", "group_managers", "blob_uploads", "send_keys",
	"thread_claims",
}

// DeleteUser deletes a user: his token, endpoints, rules, copies of letters, group roles and
// pending uploads go; the letters he sent stay, under his name. The user row stays as a tombstone
// so his name cannot be taken again. Deleting oneself is ErrForbidden, the last enabled
// administrator ErrLastAdmin, a missing or already deleted user ErrNotFound.
func (d *DB) DeleteUser(ctx context.Context, actor int64, name string) error {
	return d.inTx(ctx, func(tx *sql.Tx) error {
		var (
			id              int64
			admin, disabled bool
		)
		err := tx.QueryRowContext(ctx, `SELECT id, is_admin, disabled FROM users WHERE name=? AND deleted_at IS NULL`, name).
			Scan(&id, &admin, &disabled)
		if err != nil {
			return notFound(err, "user "+name)
		}
		if id == actor {
			return fmt.Errorf("%w: you cannot delete yourself", store.ErrForbidden)
		}
		if err := tombstone(ctx, tx, id); err != nil {
			return err
		}
		if admin && !disabled {
			if err := keepAnAdmin(ctx, tx, name); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx, actor, "user.delete", name, "")
	})
}

// tombstone removes the user's own data and leaves a disabled row with a token nobody holds.
func tombstone(ctx context.Context, tx *sql.Tx, id int64) error {
	for _, table := range userData {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id=?`, id); err != nil {
			return fmt.Errorf("delete user %d from %s: %w", id, table, err)
		}
	}
	_, hash, err := newToken()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE users SET disabled=1, is_admin=0, token_hash=?, deleted_at=? WHERE id=?`,
		hash, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("mark user %d deleted: %w", id, err)
	}
	return nil
}

// keepAnAdmin fails with ErrLastAdmin when no enabled administrator is left after removing name.
func keepAnAdmin(ctx context.Context, tx *sql.Tx, name string) error {
	var left int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_admin=1 AND disabled=0`).Scan(&left); err != nil {
		return fmt.Errorf("count administrators: %w", err)
	}
	if left == 0 {
		return fmt.Errorf("%w: %s is the last administrator", store.ErrLastAdmin, name)
	}
	return nil
}
