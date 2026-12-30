// Package sqlite implements store.Store on top of SQLite (modernc.org/sqlite, no cgo).
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	sqlite "modernc.org/sqlite" // also registers the "sqlite" driver
	sqlite3 "modernc.org/sqlite/lib"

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
	`CREATE TABLE send_keys (
		user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		key        TEXT NOT NULL,
		message_id INTEGER NOT NULL REFERENCES messages(id),
		created_at TEXT NOT NULL,
		PRIMARY KEY (user_id, key)
	);
	CREATE INDEX send_keys_created ON send_keys(created_at);`,
	// except_endpoint hides a copy at one endpoint: the sender's own, for a group letter.
	`ALTER TABLE deliveries ADD COLUMN except_endpoint TEXT;`,
	// size counts pending uploads against the storage quota; older records count as 0 until gc drops them.
	`ALTER TABLE blob_uploads ADD COLUMN size INTEGER NOT NULL DEFAULT 0;`,
	// since_message_id tells a group from an earlier one of the same name: letters with a greater id
	// were written after it was created. Existing groups get 0 and keep all their letters.
	`ALTER TABLE groups ADD COLUMN since_message_id INTEGER NOT NULL DEFAULT 0;`,
	// deleted_at marks a deleted user. The row stays so his sent letters keep their sender and
	// his name stays taken; a deleted user is also disabled, so every enabled-only query skips him.
	`ALTER TABLE users ADD COLUMN deleted_at TEXT;`,
	// post_mode says who may write to the group: anyone, members or announce (managers only).
	`ALTER TABLE groups ADD COLUMN post_mode TEXT NOT NULL DEFAULT 'anyone';`,
	// members_hidden keeps the member list to the group's own people and administrators.
	`ALTER TABLE groups ADD COLUMN members_hidden INTEGER NOT NULL DEFAULT 0;`,
	// messages_fts indexes subjects and bodies for search. The trigram tokenizer finds any
	// substring of 3+ characters, case ignored, so a word stem finds its other forms too.
	// Letters are never edited, only added and deleted, and the triggers follow both.
	`CREATE VIRTUAL TABLE messages_fts USING fts5(subject, body,
		content='messages', content_rowid='id', tokenize='trigram');
	INSERT INTO messages_fts(messages_fts) VALUES('rebuild');
	CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
		INSERT INTO messages_fts(rowid, subject, body) VALUES (new.id, new.subject, new.body);
	END;
	CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
		INSERT INTO messages_fts(messages_fts, rowid, subject, body) VALUES ('delete', old.id, old.subject, old.body);
	END;`,
	// thread_states holds the closed threads: a row means closed, reopening deletes it.
	`CREATE TABLE thread_states (
		thread_id INTEGER PRIMARY KEY,
		closed_by INTEGER NOT NULL REFERENCES users(id),
		closed_at TEXT NOT NULL,
		note      TEXT NOT NULL DEFAULT ''
	);`,
	// thread_claims holds who took a thread ("I'm on it"); closing the thread deletes the row.
	`CREATE TABLE thread_claims (
		thread_id      INTEGER PRIMARY KEY,
		user_id        INTEGER NOT NULL REFERENCES users(id),
		endpoint       TEXT NOT NULL DEFAULT '',
		taken_at       TEXT NOT NULL,
		note           TEXT NOT NULL DEFAULT '',
		took_over_from TEXT NOT NULL DEFAULT ''
	);`,
	// Deleting a letter looks up its replies and send keys, and the listing of every folder walks
	// the user's deliveries in order; without these it scanned the tables and sorted.
	`CREATE INDEX messages_in_reply_to ON messages(in_reply_to);
	CREATE INDEX send_keys_message ON send_keys(message_id);
	CREATE INDEX deliveries_user_message ON deliveries(user_id, message_id);`,
}

// inTx runs fn in a transaction that holds the write lock from its start (see _txlock in Open)
// and commits it when fn succeeds.
// Inside fn use only tx: the pool has one connection, so d.sql would wait forever.
func (d *DB) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return d.runTx(ctx, nil, fn)
}

// inReadTx is inTx for a fn that only reads: it sees one snapshot of the database and neither
// takes the write lock nor waits for it. The driver begins a ReadOnly transaction as a plain
// deferred one and does not stop fn from writing, so keeping writes out is up to the caller.
func (d *DB) inReadTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return d.runTx(ctx, &sql.TxOptions{ReadOnly: true}, fn)
}

func (d *DB) runTx(ctx context.Context, opts *sql.TxOptions, fn func(tx *sql.Tx) error) error {
	tx, err := d.sql.BeginTx(ctx, opts)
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
	sql  *sql.DB
	team string // names letters in the audit log as "<team>#<id>"; empty: bare ids
	// beforeCount, when set (tests only), runs between the listing and the counts of
	// ListMessagesCounted.
	beforeCount func()
}

// Option configures a DB at Open.
type Option func(*DB)

// WithTeam sets the server's team, used to record letters in the audit log by letter number.
func WithTeam(team string) Option { return func(d *DB) { d.team = team } }

var _ store.Store = (*DB)(nil)

// Open opens (creating if needed) the database at path and applies migrations.
func Open(path string, opts ...Option) (*DB, error) {
	q := url.Values{}
	// busy_timeout goes first: switching to WAL takes a lock another process may hold.
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(ON)")
	// A transaction takes the write lock when it begins. One that read first and then wrote would
	// get SQLITE_BUSY at once, without busy_timeout, when another process is writing or has written
	// since the read. Transactions that only read go through inReadTx and take no write lock.
	q.Set("_txlock", "immediate")
	conn, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// One connection serialises writers and avoids SQLITE_BUSY.
	conn.SetMaxOpenConns(1)
	db := &DB{sql: conn}
	for _, opt := range opts {
		opt(db)
	}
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

// migrate applies the missing migrations. Each one runs under BEGIN IMMEDIATE and re-reads
// user_version inside the transaction, so servers, init and backup opening the same file at
// once apply every migration exactly once.
func (d *DB) migrate() error {
	deadline := time.Now().Add(migrateBusyWait)
	for {
		err := d.migrateOnce()
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		// Switching a new file to WAL can fail with SQLITE_BUSY without waiting on
		// busy_timeout while another process does the same; try again shortly.
		time.Sleep(migrateBusyPause)
	}
}

const (
	migrateBusyWait  = 10 * time.Second
	migrateBusyPause = 20 * time.Millisecond
)

func (d *DB) migrateOnce() error {
	ctx := context.Background()
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer conn.Close()
	for {
		done, err := migrateStep(ctx, conn)
		if err != nil || done {
			return err
		}
	}
}

// isBusy reports whether err is SQLITE_BUSY (or one of its extended codes).
func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_BUSY
}

// migrateStep applies the next migration, if any, in one immediate transaction.
func migrateStep(ctx context.Context, conn *sql.Conn) (done bool, err error) {
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return false, fmt.Errorf("migrate: begin: %w", err)
	}
	defer func() {
		if err != nil {
			_, _ = conn.ExecContext(ctx, `ROLLBACK`)
		}
	}()
	var v int
	if err := conn.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		return false, fmt.Errorf("read user_version: %w", err)
	}
	if v > len(migrations) {
		return false, fmt.Errorf("database schema %d is newer than this server (knows %d); run a newer tamx", v, len(migrations))
	}
	if v == len(migrations) {
		_, err = conn.ExecContext(ctx, `COMMIT`)
		return true, err
	}
	if _, err := conn.ExecContext(ctx, migrations[v]); err != nil {
		return false, fmt.Errorf("migration %d: %w", v+1, err)
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
		return false, fmt.Errorf("set user_version %d: %w", v+1, err)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return false, fmt.Errorf("migration %d: commit: %w", v+1, err)
	}
	return false, nil
}
