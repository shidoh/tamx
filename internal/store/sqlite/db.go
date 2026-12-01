// Package sqlite implements store.Store on top of SQLite (modernc.org/sqlite, no cgo).
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/shidoh/tamx/internal/store"
)

// migrations[i] upgrades the schema from user_version i to i+1.
var migrations = []string{
	`CREATE TABLE users (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		name       TEXT NOT NULL UNIQUE,
		is_admin   INTEGER NOT NULL DEFAULT 0,
		token_hash TEXT NOT NULL UNIQUE,
		created_at TEXT NOT NULL
	);
	CREATE TABLE groups (
		id   INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE
	);
	CREATE TABLE group_members (
		group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
		user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		PRIMARY KEY (group_id, user_id)
	);`,
	`CREATE TABLE messages (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		thread_id       INTEGER NOT NULL,
		in_reply_to     INTEGER REFERENCES messages(id),
		sender_id       INTEGER NOT NULL REFERENCES users(id),
		subject         TEXT NOT NULL,
		body            TEXT NOT NULL,
		kind            TEXT NOT NULL,
		client          TEXT NOT NULL,
		recipients_json TEXT NOT NULL,
		created_at      TEXT NOT NULL
	);
	CREATE INDEX messages_thread ON messages(thread_id, id);
	CREATE INDEX messages_sender ON messages(sender_id, id);
	CREATE TABLE attachments (
		message_id INTEGER NOT NULL REFERENCES messages(id),
		name       TEXT NOT NULL,
		sha256     TEXT NOT NULL,
		size       INTEGER NOT NULL
	);
	CREATE INDEX attachments_message ON attachments(message_id);
	CREATE TABLE deliveries (
		message_id INTEGER NOT NULL REFERENCES messages(id),
		user_id    INTEGER NOT NULL REFERENCES users(id),
		folder     TEXT NOT NULL,
		is_read    INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (message_id, user_id)
	);
	CREATE INDEX deliveries_user_folder ON deliveries(user_id, folder, message_id);`,
	`CREATE TABLE rules (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id     INTEGER NOT NULL REFERENCES users(id),
		position    INTEGER NOT NULL,
		cond_json   TEXT NOT NULL,
		action_json TEXT NOT NULL
	);
	CREATE INDEX rules_user ON rules(user_id, position, id);`,
	`CREATE TABLE endpoints (
		user_id   INTEGER NOT NULL REFERENCES users(id),
		name      TEXT NOT NULL,
		last_seen TEXT NOT NULL,
		PRIMARY KEY (user_id, name)
	);
	ALTER TABLE deliveries ADD COLUMN target_endpoint TEXT;
	ALTER TABLE messages ADD COLUMN sender_endpoint TEXT;`,
	`ALTER TABLE groups ADD COLUMN is_open INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE group_managers (
		group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
		user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		PRIMARY KEY (group_id, user_id)
	);
	CREATE TABLE audit (
		id       INTEGER PRIMARY KEY AUTOINCREMENT,
		ts       TEXT NOT NULL,
		actor_id INTEGER REFERENCES users(id),
		action   TEXT NOT NULL,
		target   TEXT NOT NULL,
		detail   TEXT NOT NULL DEFAULT ''
	);`,
	`CREATE TABLE blob_uploads (
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		sha256     TEXT NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (user_id, sha256)
	);
	CREATE INDEX attachments_sha ON attachments(sha256);`,
}

// inTx runs fn in a transaction and commits it when fn succeeds.
// Inside fn use only tx: the pool has one connection, so d.sql would wait forever.
func (d *DB) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// DB is the SQLite-backed store.
type DB struct {
	sql *sql.DB
}

var _ store.Store = (*DB)(nil)

// Open opens (creating if needed) the database at path and applies migrations.
func Open(path string) (*DB, error) {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(ON)")
	q.Add("_pragma", "busy_timeout(5000)")
	conn, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// One connection serialises writers and avoids SQLITE_BUSY.
	conn.SetMaxOpenConns(1)
	db := &DB{sql: conn}
	if err := db.migrate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return db, nil
}

// Ping runs a trivial query to check that the database answers.
func (d *DB) Ping(ctx context.Context) error {
	var one int
	if err := d.sql.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
		return fmt.Errorf("ping sqlite: %w", err)
	}
	return nil
}

// Close releases the database.
func (d *DB) Close() error { return d.sql.Close() }

func (d *DB) migrate() error {
	var version int
	if err := d.sql.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	for v := version; v < len(migrations); v++ {
		tx, err := d.sql.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[v]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d: %w", v+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("set user_version %d: %w", v+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
