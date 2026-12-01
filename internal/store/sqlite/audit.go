package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/shidoh/tamx/internal/store"
)

// writeAudit records an administrative action inside the transaction that makes it.
// actor 0 is the system (for example, `tamx init`).
func writeAudit(ctx context.Context, tx *sql.Tx, actor int64, action, target, detail string) error {
	var actorID sql.NullInt64
	if actor != 0 {
		actorID = sql.NullInt64{Int64: actor, Valid: true}
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO audit(ts, actor_id, action, target, detail) VALUES (?,?,?,?,?)`,
		time.Now().UTC().Format(time.RFC3339), actorID, action, target, detail)
	if err != nil {
		return fmt.Errorf("write audit: %w", err)
	}
	return nil
}

// Audit returns the latest limit entries, newest first.
func (d *DB) Audit(ctx context.Context, limit int) ([]store.AuditEntry, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT a.id, a.ts, COALESCE(u.name, ''), a.action, a.target, a.detail
		 FROM audit a LEFT JOIN users u ON u.id=a.actor_id ORDER BY a.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.AuditEntry{}
	for rows.Next() {
		var (
			e  store.AuditEntry
			ts string
		)
		if err := rows.Scan(&e.ID, &ts, &e.Actor, &e.Action, &e.Target, &e.Detail); err != nil {
			return nil, err
		}
		if e.Time, err = time.Parse(time.RFC3339, ts); err != nil {
			return nil, fmt.Errorf("audit %d: %w", e.ID, err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
