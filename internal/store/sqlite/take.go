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

// TakeThread makes actor at endpoint the holder of the thread of letter id. The check and the
// write share one transaction, so of two agents taking the same thread only the first wins.
func (d *DB) TakeThread(ctx context.Context, actor store.User, endpoint string, id int64, note string, force bool) (store.Claim, error) {
	if utf8.RuneCountInString(note) > store.MaxThreadNoteRunes {
		return store.Claim{}, fmt.Errorf("%w: the note is longer than %d characters", store.ErrBadSelection, store.MaxThreadNoteRunes)
	}
	var out store.Claim
	err := d.inTx(ctx, func(tx *sql.Tx) error {
		thread, err := threadOf(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		var closed bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM thread_states WHERE thread_id=?)`, thread).
			Scan(&closed); err != nil {
			return err
		}
		if closed {
			return fmt.Errorf("%w: the thread is closed; reopen it before taking it", store.ErrConflict)
		}
		held, heldEndpoint, err := threadHolder(ctx, tx, thread)
		if err != nil {
			return err
		}
		overFrom := ""
		if held != nil && !(held.UserID == actor.ID && heldEndpoint == endpoint) {
			if !force {
				return &store.TakenError{Claim: *held}
			}
			overFrom = held.By
		}
		now := time.Now().UTC()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO thread_claims(thread_id, user_id, endpoint, taken_at, note, took_over_from) VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT(thread_id) DO UPDATE SET user_id=excluded.user_id, endpoint=excluded.endpoint,
			   taken_at=excluded.taken_at, note=excluded.note, took_over_from=excluded.took_over_from`,
			thread, actor.ID, endpoint, now.Format(timeLayout), note, overFrom); err != nil {
			return err
		}
		by := actor.Name
		if endpoint != "" {
			by += endpointSep + endpoint
		}
		out = store.Claim{By: by, Note: note, TookOverFrom: overFrom, At: now, UserID: actor.ID}
		return nil
	})
	return out, err
}

// DropThread releases the thread of letter id.
func (d *DB) DropThread(ctx context.Context, actor store.User, id int64) error {
	return d.inTx(ctx, func(tx *sql.Tx) error {
		thread, err := threadOf(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		held, _, err := threadHolder(ctx, tx, thread)
		if err != nil || held == nil {
			return err
		}
		if held.UserID != actor.ID && !actor.Admin {
			return fmt.Errorf("%w: %s holds the thread; only they drop it, or take it over with force", store.ErrForbidden, held.By)
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM thread_claims WHERE thread_id=?`, thread)
		return err
	})
}

// ThreadClaim says who holds the thread, nil when nobody does.
func (d *DB) ThreadClaim(ctx context.Context, threadID int64) (*store.Claim, error) {
	c, _, err := threadHolder(ctx, d.sql, threadID)
	return c, err
}

// threadHolder loads the claim on a thread and its holder's endpoint; nil when nobody holds it.
func threadHolder(ctx context.Context, q queryer, thread int64) (*store.Claim, string, error) {
	var (
		c        store.Claim
		endpoint string
		at       string
	)
	err := q.QueryRowContext(ctx,
		`SELECT `+holderExpr+`, tc.endpoint, tc.user_id, tc.taken_at, tc.note, tc.took_over_from
		 FROM thread_claims tc JOIN users tu ON tu.id=tc.user_id WHERE tc.thread_id=?`, thread).
		Scan(&c.By, &endpoint, &c.UserID, &at, &c.Note, &c.TookOverFrom)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("claim on thread %d: %w", thread, err)
	}
	if c.At, err = time.Parse(timeLayout, at); err != nil {
		return nil, "", fmt.Errorf("parse taken_at of thread %d: %w", thread, err)
	}
	return &c, endpoint, nil
}
