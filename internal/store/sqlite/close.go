package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/shidoh/tamx/internal/store"
)

// CloseThread marks the thread of letter id closed, by actor, with note; closing a closed
// thread replaces who, when and why.
func (d *DB) CloseThread(ctx context.Context, actor store.User, id int64, note string) error {
	if utf8.RuneCountInString(note) > store.MaxThreadNoteRunes {
		return fmt.Errorf("%w: the note is longer than %d characters", store.ErrBadSelection, store.MaxThreadNoteRunes)
	}
	return d.inTx(ctx, func(tx *sql.Tx) error {
		thread, err := threadOf(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO thread_states(thread_id, closed_by, closed_at, note) VALUES (?, ?, ?, ?)
			 ON CONFLICT(thread_id) DO UPDATE SET closed_by=excluded.closed_by, closed_at=excluded.closed_at, note=excluded.note`,
			thread, actor.ID, time.Now().UTC().Format(timeLayout), note)
		if err != nil {
			return err
		}
		// a closed matter needs nobody on it
		_, err = tx.ExecContext(ctx, `DELETE FROM thread_claims WHERE thread_id=?`, thread)
		return err
	})
}

// ReopenThread opens the thread of letter id again; an open thread stays open.
func (d *DB) ReopenThread(ctx context.Context, actor store.User, id int64) error {
	return d.inTx(ctx, func(tx *sql.Tx) error {
		thread, err := threadOf(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM thread_states WHERE thread_id=?`, thread)
		return err
	})
}

// ThreadClosure says how the thread was closed, nil when it is open.
func (d *DB) ThreadClosure(ctx context.Context, threadID int64) (*store.Closure, error) {
	var (
		c  store.Closure
		at string
	)
	err := d.sql.QueryRowContext(ctx,
		`SELECT u.name, ts.closed_at, ts.note FROM thread_states ts JOIN users u ON u.id=ts.closed_by
		 WHERE ts.thread_id=?`, threadID).Scan(&c.By, &at, &c.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("closure of thread %d: %w", threadID, err)
	}
	if c.At, err = time.Parse(timeLayout, at); err != nil {
		return nil, fmt.Errorf("parse closed_at of thread %d: %w", threadID, err)
	}
	return &c, nil
}

// threadOf returns the thread of letter id when actor may change it: an administrator, or
// someone who sent or got a letter of that thread. Anyone else gets ErrNotFound, as for a
// letter that does not exist.
func threadOf(ctx context.Context, q queryer, actor store.User, id int64) (int64, error) {
	var thread int64
	err := q.QueryRowContext(ctx, `SELECT thread_id FROM messages WHERE id=?`, id).Scan(&thread)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%w: letter %d", store.ErrNotFound, id)
	}
	if err != nil {
		return 0, err
	}
	if actor.Admin {
		return thread, nil
	}
	var in bool
	if err := q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM messages m WHERE m.thread_id=? AND (m.sender_id=?
		   OR EXISTS (SELECT 1 FROM deliveries d WHERE d.message_id=m.id AND d.user_id=?)))`,
		thread, actor.ID, actor.ID).Scan(&in); err != nil {
		return 0, err
	}
	if !in {
		return 0, fmt.Errorf("%w: letter %d", store.ErrNotFound, id)
	}
	return thread, nil
}
