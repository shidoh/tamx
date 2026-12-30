package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
	timeLayout       = time.RFC3339Nano
)

// CreateMessage stores a message and one delivery per resulting recipient in a single transaction.
func (d *DB) CreateMessage(ctx context.Context, m store.NewMessage, route store.Router) (model.Message, error) {
	if !m.Kind.Valid() {
		return model.Message{}, fmt.Errorf("invalid kind %q", m.Kind)
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return model.Message{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var sender string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM users WHERE id=?`, m.SenderID).Scan(&sender); err != nil {
		return model.Message{}, notFoundOr(err, "sender")
	}
	if m.IdempotencyKey != "" {
		prev, found, err := sentWithKey(ctx, tx, m.SenderID, m.IdempotencyKey)
		if err != nil || found {
			return prev, err
		}
	}
	threadID, to, err := replyContext(ctx, tx, m, sender)
	if err != nil {
		return model.Message{}, err
	}
	if to, err = allowedRecipients(ctx, tx, m.SenderID, to, m.InReplyTo != nil); err != nil {
		return model.Message{}, err
	}
	if len(to) == 0 {
		return model.Message{}, store.ErrNoRecipients
	}
	deliveries, unknown, err := resolveDeliveries(ctx, tx, to, m.SenderID, m.SenderEndpoint)
	if err != nil {
		return model.Message{}, err
	}
	if len(unknown) > 0 {
		return model.Message{}, store.NewUnknownRecipientsError(unknown)
	}
	if len(deliveries) == 0 {
		// e.g. the only member of a group writes to it: nobody would ever see the letter.
		return model.Message{}, store.ErrNoRecipients
	}
	if m.CheckAttachment != nil {
		for _, a := range m.Attachments {
			if err := m.CheckAttachment(a); err != nil {
				return model.Message{}, err
			}
		}
	}

	from := model.Address{Name: sender, Endpoint: m.SenderEndpoint}.Local()
	msg := model.Message{
		InReplyTo: m.InReplyTo, From: from, To: to, Subject: m.Subject, Body: m.Body,
		Kind: m.Kind, Client: m.Client, Attachments: m.Attachments, CreatedAt: time.Now().UTC(),
	}
	if err := insertMessage(ctx, tx, &msg, m.SenderID, m.SenderEndpoint, threadID); err != nil {
		return model.Message{}, err
	}
	if m.InReplyTo != nil { // a new letter in a closed thread opens it again
		if _, err := tx.ExecContext(ctx, `DELETE FROM thread_states WHERE thread_id=?`, msg.ThreadID); err != nil {
			return model.Message{}, fmt.Errorf("reopen thread %d: %w", msg.ThreadID, err)
		}
	}
	if m.IdempotencyKey != "" {
		if err := rememberKey(ctx, tx, m.SenderID, m.IdempotencyKey, msg.ID); err != nil {
			return model.Message{}, err
		}
	}
	var senderGroups []string
	if route != nil {
		if senderGroups, err = groupNamesOf(ctx, tx, m.SenderID); err != nil {
			return model.Message{}, err
		}
	}
	for _, dl := range deliveries {
		uid := dl.userID
		act := model.Action{}
		if route != nil {
			var in store.RouteInput
			in, err = routeInput(ctx, tx, uid, senderGroups, msg)
			if err != nil {
				return model.Message{}, err
			}
			act = route(in)
		}
		if act.Ignore {
			continue // the sender is not told; the letter stays in their Sent
		}
		folder := act.Folder
		if model.ValidateFolder(folder) != nil {
			folder = model.FolderInbox
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO deliveries(message_id, user_id, folder, is_read, target_endpoint, except_endpoint) VALUES (?,?,?,?,?,?)`,
			msg.ID, uid, folder, act.MarkRead, nullString(dl.target), nullString(dl.except)); err != nil {
			return model.Message{}, err
		}
	}
	return msg, tx.Commit()
}

// sentWithKey finds the letter the user sent with key within store.IdempotencyWindow.
func sentWithKey(ctx context.Context, tx *sql.Tx, userID int64, key string) (model.Message, bool, error) {
	cutoff := time.Now().UTC().Add(-store.IdempotencyWindow).Format(timeLayout)
	var (
		m      model.Message
		toJSON string
	)
	err := tx.QueryRowContext(ctx,
		`SELECT m.id, m.thread_id, m.recipients_json FROM send_keys k JOIN messages m ON m.id=k.message_id
		 WHERE k.user_id=? AND k.key=? AND k.created_at>?`, userID, key, cutoff).Scan(&m.ID, &m.ThreadID, &toJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Message{}, false, nil
	}
	if err != nil {
		return model.Message{}, false, fmt.Errorf("look up send key: %w", err)
	}
	if err := json.Unmarshal([]byte(toJSON), &m.To); err != nil {
		return model.Message{}, false, fmt.Errorf("recipients of message %d: %w", m.ID, err)
	}
	return m, true, nil
}

// rememberKey stores the key of a send and forgets keys older than the window.
func rememberKey(ctx context.Context, tx *sql.Tx, userID int64, key string, messageID int64) error {
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `DELETE FROM send_keys WHERE created_at<=?`,
		now.Add(-store.IdempotencyWindow).Format(timeLayout)); err != nil {
		return fmt.Errorf("expire send keys: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO send_keys(user_id, key, message_id, created_at) VALUES (?,?,?,?)`,
		userID, key, messageID, now.Format(timeLayout)); err != nil {
		return fmt.Errorf("remember send key: %w", err)
	}
	return nil
}

func insertMessage(ctx context.Context, tx *sql.Tx, msg *model.Message, senderID int64, senderEndpoint string, threadID int64) error {
	rj, err := json.Marshal(msg.To)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO messages(thread_id, in_reply_to, sender_id, sender_endpoint, subject, body, kind, client, recipients_json, created_at)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		threadID, msg.InReplyTo, senderID, nullString(senderEndpoint), msg.Subject, msg.Body, string(msg.Kind), msg.Client, string(rj),
		msg.CreatedAt.Format(timeLayout))
	if err != nil {
		return err
	}
	msg.ID, err = res.LastInsertId()
	if err != nil {
		return err
	}
	if threadID == 0 {
		threadID = msg.ID
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET thread_id=? WHERE id=?`, threadID, msg.ID); err != nil {
			return err
		}
	}
	msg.ThreadID = threadID
	for _, a := range msg.Attachments {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO attachments(message_id, name, sha256, size) VALUES (?,?,?,?)`,
			msg.ID, a.Name, a.SHA256, a.Size); err != nil {
			return err
		}
	}
	return nil
}

// loadMessage reads a message the user sent or received; anything else is ErrNotFound.
func loadMessage(ctx context.Context, q queryer, userID, id int64) (model.Message, error) {
	var (
		msg       model.Message
		inReplyTo sql.NullInt64
		kind, rj  string
		created   string
	)
	err := q.QueryRowContext(ctx,
		`SELECT m.id, m.thread_id, m.in_reply_to, `+fromExpr("u")+`, m.subject, m.body, m.kind, m.client, m.recipients_json, m.created_at
		 FROM messages m JOIN users u ON u.id = m.sender_id
		 WHERE m.id=? AND (m.sender_id=? OR EXISTS (SELECT 1 FROM deliveries d WHERE d.message_id=m.id AND d.user_id=?))`,
		id, userID, userID).Scan(&msg.ID, &msg.ThreadID, &inReplyTo, &msg.From, &msg.Subject, &msg.Body,
		&kind, &msg.Client, &rj, &created)
	if err != nil {
		return model.Message{}, notFoundOr(err, fmt.Sprintf("message %d", id))
	}
	msg.Kind = model.Kind(kind)
	if inReplyTo.Valid {
		v := inReplyTo.Int64
		msg.InReplyTo = &v
	}
	if err := json.Unmarshal([]byte(rj), &msg.To); err != nil {
		return model.Message{}, fmt.Errorf("decode recipients of message %d: %w", id, err)
	}
	if msg.CreatedAt, err = time.Parse(timeLayout, created); err != nil {
		return model.Message{}, fmt.Errorf("parse created_at of message %d: %w", id, err)
	}
	rows, err := q.QueryContext(ctx, `SELECT name, sha256, size FROM attachments WHERE message_id=? ORDER BY rowid`, id)
	if err != nil {
		return model.Message{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var a model.Attachment
		if err := rows.Scan(&a.Name, &a.SHA256, &a.Size); err != nil {
			return model.Message{}, err
		}
		msg.Attachments = append(msg.Attachments, a)
	}
	return msg, rows.Err()
}

func notFoundOr(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", store.ErrNotFound, what)
	}
	return err
}

// GetMessage returns a message to its sender or one of its recipients; anyone else gets ErrNotFound.
func (d *DB) GetMessage(ctx context.Context, userID, id int64) (model.Message, error) {
	return loadMessage(ctx, d.sql, userID, id)
}

// listSQL builds the listing query of ListMessages.
func listSQL(userID int64, q store.ListQuery) (string, []any) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	base, args, order := listFilterSQL(userID, q)
	var sb strings.Builder
	sb.WriteString(base)
	if q.Watch {
		sb.WriteString(` AND ` + order + `>? ORDER BY ` + order + ` ASC LIMIT ?`)
		return sb.String(), append(args, q.AfterID, limit)
	}
	if q.BeforeID > 0 {
		sb.WriteString(` AND ` + order + `<?`)
		args = append(args, q.BeforeID)
	}
	sb.WriteString(` ORDER BY ` + order + ` DESC LIMIT ?`)
	args = append(args, limit)
	return sb.String(), args
}

// closedExpr says whether the thread of letter m is closed.
const closedExpr = `EXISTS (SELECT 1 FROM thread_states ts WHERE ts.thread_id=m.thread_id)`

// unansweredExpr says whether letter m is a request nobody but its sender has written after in its
// thread, which is open. The sender's awaiting requests and the recipients' owed ones share it, so
// a request leaves both listings at once.
const unansweredExpr = `m.kind='request' AND NOT ` + closedExpr + ` AND NOT EXISTS (
			SELECT 1 FROM messages r WHERE r.thread_id=m.thread_id AND r.id>m.id AND r.sender_id<>m.sender_id)`

// takenByExpr is who holds the thread of letter m (name or name+endpoint), NULL for nobody.
const takenByExpr = `(SELECT ` + holderExpr + ` FROM thread_claims tc JOIN users tu ON tu.id=tc.user_id
		WHERE tc.thread_id=m.thread_id)`

// holderExpr renders the holder of claim tc (with its user tu) as an address.
const holderExpr = `tu.name || CASE WHEN tc.endpoint<>'' THEN '+' || tc.endpoint ELSE '' END`

// listCols is the column list every listing selects, in the order listMessages scans it;
// the three %s are the id, is_read and folder expressions. allFoldersSQL joins two listings with
// UNION ALL, and SQLite takes each branch in index order only when both give a column the same
// type affinity (a bare literal has none) and the id is the column the branch's index is on;
// otherwise it builds the whole result and sorts it.
var listCols = `SELECT %s AS id, m.thread_id, ` + fromExpr("su") + `, m.subject, m.kind, %s AS is_read, %s AS folder,
		(SELECT COUNT(*) FROM attachments a WHERE a.message_id=m.id), m.created_at, m.recipients_json,
		m.in_reply_to, ` + closedExpr + ` AS closed, ` + takenByExpr + ` AS taken_by
		FROM messages m JOIN users su ON su.id=m.sender_id `

// listFilterSQL builds the listing query without paging (BeforeID, ORDER BY, LIMIT); order is
// the id column the listing sorts on. ListMessages and CountMessages share it, so their
// filters cannot drift apart.
func listFilterSQL(userID int64, q store.ListQuery) (string, []any, string) {
	folder := q.Folder
	if folder == "" {
		folder = model.FolderInbox
	}
	switch {
	case q.Watch && folder == model.FolderAll:
		base, args := deliveriesSQL(userID, q, "")
		return base, args, "dl.message_id"
	case q.Owed:
		base, args := owedSQL(userID, q)
		return base, args, "dl.message_id"
	case q.Awaiting || folder == model.FolderSent:
		base, args := sentSQL(userID, q)
		return base, args, "m.id"
	case folder == model.FolderAll:
		base, args := allFoldersSQL(userID, q)
		return base, args, "id"
	default:
		// In one folder the order is the deliveries' message_id, so SQLite walks
		// deliveries_user_folder in order instead of sorting.
		base, args := deliveriesSQL(userID, q, folder)
		return base, args, "dl.message_id"
	}
}

// allFoldersSQL lists the user's deliveries in every folder and the letters he sent without a
// copy of his own visible to q.Endpoint; a letter he sent himself is listed once, by its
// delivery where the endpoint sees it, otherwise as the Sent copy. The outer query
// exposes the columns by name, so listSQL pages it on id and countMessages counts is_read.
func allFoldersSQL(userID int64, q store.ListQuery) (string, []any) {
	base, args := deliveriesSQL(userID, q, "")
	if !q.UnreadOnly { // sent letters are read
		sent, sentArgs := sentSQL(userID, q)
		ownCond, ownArgs := endpointCond("own", q)
		base += ` UNION ALL ` + sent +
			` AND NOT EXISTS (SELECT 1 FROM deliveries own WHERE own.message_id=m.id AND own.user_id=?` + ownCond + `)`
		args = append(append(append(args, sentArgs...), userID), ownArgs...)
	}
	return `SELECT * FROM (` + base + `) WHERE 1`, args
}

// sentSQL lists the letters the user sent, or with q.Awaiting his requests awaiting an answer.
func sentSQL(userID int64, q store.ListQuery) (string, []any) {
	var sb strings.Builder
	fmt.Fprintf(&sb, listCols, "m.id", "CAST(1 AS INTEGER)", `CAST('`+model.FolderSent+`' AS TEXT)`)
	sb.WriteString(`WHERE m.sender_id=?`)
	args := []any{userID}
	if q.Awaiting {
		// A request awaits an answer from someone else; letters only to oneself never do.
		sb.WriteString(` AND ` + unansweredExpr + `
			AND EXISTS (SELECT 1 FROM json_each(m.recipients_json) j
				WHERE j.value<>su.name AND substr(j.value, 1, length(su.name)+1)<>su.name||'+')`)
	}
	return withFilters(&sb, args, q)
}

// deliveriesSQL lists the user's deliveries in folder, or in every folder when folder is "".
func deliveriesSQL(userID int64, q store.ListQuery, folder string) (string, []any) {
	var sb strings.Builder
	fmt.Fprintf(&sb, listCols, "dl.message_id", "dl.is_read", "dl.folder")
	sb.WriteString(`JOIN deliveries dl ON dl.message_id=m.id WHERE dl.user_id=?`)
	args := []any{userID}
	if folder != "" {
		sb.WriteString(` AND dl.folder=?`)
		args = append(args, folder)
	}
	if q.UnreadOnly {
		sb.WriteString(` AND dl.is_read=0`)
	}
	cond, condArgs := endpointCond("dl", q)
	sb.WriteString(cond)
	return withFilters(&sb, append(args, condArgs...), q)
}

// owedSQL lists the requests someone else sent the user that nobody has answered, in every folder
// but Muted. It walks deliveries_user_message in order, as the listing of every folder does.
func owedSQL(userID int64, q store.ListQuery) (string, []any) {
	base, args := deliveriesSQL(userID, q, "")
	return base + ` AND m.sender_id<>dl.user_id AND dl.folder<>'` + model.FolderMuted + `' AND ` + unansweredExpr, args
}

// endpointCond hides deliveries (table alias) targeted at another endpoint of the user than
// q.Endpoint; it is empty without an endpoint or with q.All.
func endpointCond(alias string, q store.ListQuery) (string, []any) {
	if q.Endpoint == "" || q.All {
		return "", nil
	}
	return ` AND (` + alias + `.target_endpoint IS NULL OR ` + alias + `.target_endpoint=?)
			AND (` + alias + `.except_endpoint IS NULL OR ` + alias + `.except_endpoint<>?)`,
		[]any{q.Endpoint, q.Endpoint}
}

// withFilters adds the sender and thread filters of a listing.
func withFilters(sb *strings.Builder, args []any, q store.ListQuery) (string, []any) {
	if q.From != "" {
		sb.WriteString(` AND su.name=?`)
		args = append(args, q.From)
	}
	if q.Thread != 0 {
		sb.WriteString(` AND m.thread_id=?`)
		args = append(args, q.Thread)
	}
	if q.OpenOnly {
		sb.WriteString(` AND NOT ` + closedExpr)
	}
	if len(searchWords(q.Search)) > 0 {
		sb.WriteString(` AND m.id IN (SELECT rowid FROM messages_fts WHERE messages_fts MATCH ?)`)
		args = append(args, matchExpr(q.Search))
	}
	return sb.String(), args
}

// searchWords splits a search into words. Double quotes are dropped: they could only be FTS5
// syntax, and a search is plain words.
func searchWords(search string) []string {
	return strings.Fields(strings.ReplaceAll(search, `"`, " "))
}

// matchExpr turns search words into an FTS5 query that needs every word as a plain string:
// each is quoted, so FTS5 syntax in them (AND, *, column:) is just text.
func matchExpr(search string) string {
	words := searchWords(search)
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = `"` + w + `"`
	}
	return strings.Join(quoted, " ")
}

// checkSearch refuses a search with a word too short for the trigram index, which would
// match nothing.
func checkSearch(search string) error {
	for _, w := range searchWords(search) {
		if utf8.RuneCountInString(w) < store.MinSearchRunes {
			return fmt.Errorf("%w: search words need at least %d characters: %q", store.ErrBadSelection, store.MinSearchRunes, w)
		}
	}
	return nil
}

// CountMessages counts the letters a listing with q would show without paging, and the unread among them.
func (d *DB) CountMessages(ctx context.Context, userID int64, q store.ListQuery) (total, unread int, err error) {
	return countMessages(ctx, d.sql, userID, q)
}

func countMessages(ctx context.Context, db queryer, userID int64, q store.ListQuery) (total, unread int, err error) {
	if err := checkSearch(q.Search); err != nil {
		return 0, 0, err
	}
	base, args, _ := listFilterSQL(userID, q)
	err = db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(is_read=0), 0) FROM (`+base+`)`, args...).Scan(&total, &unread)
	return total, unread, err
}

// LastMessageID returns the newest letter id, 0 when there is none.
func (d *DB) LastMessageID(ctx context.Context) (int64, error) {
	var id int64
	if err := d.sql.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM messages`).Scan(&id); err != nil {
		return 0, fmt.Errorf("last message id: %w", err)
	}
	return id, nil
}

// ListMessages lists headers newest first, or with q.Watch the new ones oldest first.
func (d *DB) ListMessages(ctx context.Context, userID int64, q store.ListQuery) ([]store.Header, error) {
	return listMessages(ctx, d.sql, userID, q)
}

// ListMessagesCounted lists as ListMessages and counts as CountMessages do, in one transaction:
// the counts describe the same state of the mailbox as the letters listed.
func (d *DB) ListMessagesCounted(ctx context.Context, userID int64, q store.ListQuery) (hs []store.Header, total, unread int, err error) {
	err = d.inReadTx(ctx, func(tx *sql.Tx) error {
		var err error
		if hs, err = listMessages(ctx, tx, userID, q); err != nil {
			return err
		}
		if d.beforeCount != nil {
			d.beforeCount()
		}
		total, unread, err = countMessages(ctx, tx, userID, q)
		return err
	})
	if err != nil {
		return nil, 0, 0, err
	}
	return hs, total, unread, nil
}

func listMessages(ctx context.Context, db queryer, userID int64, q store.ListQuery) ([]store.Header, error) {
	if err := checkSearch(q.Search); err != nil {
		return nil, err
	}
	if q.Watch && (q.BeforeID != 0 || q.Awaiting || q.Owed || q.Folder == model.FolderSent) {
		return nil, fmt.Errorf("%w: a watch reports new deliveries: no before, awaiting, owed or Sent", store.ErrBadSelection)
	}
	if q.From != "" {
		var known bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE name=?)`, q.From).Scan(&known); err != nil {
			return nil, err
		}
		if !known {
			return nil, store.NewUnknownRecipientsError([]string{q.From})
		}
	}
	groups, err := groupNames(ctx, db)
	if err != nil {
		return nil, err
	}
	query, args := listSQL(userID, q)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Header{}
	for rows.Next() {
		var (
			h       store.Header
			kind    string
			created string
			toJSON  string
			replyTo sql.NullInt64
			takenBy sql.NullString
		)
		if err := rows.Scan(&h.ID, &h.ThreadID, &h.From, &h.Subject, &kind, &h.Read, &h.Folder,
			&h.AttachmentCount, &created, &toJSON, &replyTo, &h.Closed, &takenBy); err != nil {
			return nil, err
		}
		if replyTo.Valid {
			h.InReplyTo = &replyTo.Int64
		}
		h.TakenBy = takenBy.String
		if err := json.Unmarshal([]byte(toJSON), &h.To); err != nil {
			return nil, fmt.Errorf("recipients of message %d: %w", h.ID, err)
		}
		h.Groups = groupsAmong(h.To, groups)
		h.Kind = model.Kind(kind)
		if h.CreatedAt, err = time.Parse(timeLayout, created); err != nil {
			return nil, fmt.Errorf("parse created_at of message %d: %w", h.ID, err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// MarkRead marks the user's delivery of a message as read. For the sender of a message
// without a copy of his own it is a no-op; for anyone else without a copy it is ErrNotFound.
func (d *DB) MarkRead(ctx context.Context, userID, id int64) error {
	res, err := d.sql.ExecContext(ctx, `UPDATE deliveries SET is_read=1 WHERE message_id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	var isSender bool
	if err := d.sql.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM messages WHERE id=? AND sender_id=?)`, id, userID).Scan(&isSender); err != nil {
		return err
	}
	if !isSender {
		return fmt.Errorf("%w: message %d", store.ErrNotFound, id)
	}
	return nil
}

// Move files the user's deliveries into folder; all or nothing.
func (d *DB) Move(ctx context.Context, userID int64, sel store.Selection, folder string) ([]int64, error) {
	if err := model.ValidateFolder(folder); err != nil {
		return nil, err
	}
	if err := sel.Validate(); err != nil {
		return nil, err
	}
	var moved []int64
	err := d.inTx(ctx, func(tx *sql.Tx) error {
		for _, id := range sel.IDs {
			res, err := tx.ExecContext(ctx, `UPDATE deliveries SET folder=? WHERE message_id=? AND user_id=?`, folder, id, userID)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%w: message %d", store.ErrNotFound, id)
			}
			moved = append(moved, id)
		}
		for _, r := range sel.Ranges {
			ids, err := queryIDs(ctx, tx, `UPDATE deliveries SET folder=? WHERE user_id=? AND message_id BETWEEN ? AND ?
				RETURNING message_id`, folder, userID, r.From, r.To)
			if err != nil {
				return err
			}
			moved = append(moved, ids...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sortedUnique(moved), nil
}

// queryIDs runs a query returning one id column and collects the ids.
func queryIDs(ctx context.Context, q queryer, query string, args ...any) ([]int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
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

// sortedUnique returns ids ascending without repeats.
func sortedUnique(ids []int64) []int64 {
	slices.Sort(ids)
	return slices.Compact(ids)
}

func routeInput(ctx context.Context, q queryer, uid int64, senderGroups []string, msg model.Message) (store.RouteInput, error) {
	var name string
	if err := q.QueryRowContext(ctx, `SELECT name FROM users WHERE id=?`, uid).Scan(&name); err != nil {
		return store.RouteInput{}, err
	}
	rules, err := loadRules(ctx, q, uid)
	if err != nil {
		return store.RouteInput{}, err
	}
	return store.RouteInput{Recipient: name, Rules: rules, SenderGroups: senderGroups, Msg: msg}, nil
}

func groupNamesOf(ctx context.Context, q queryer, userID int64) ([]string, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT g.name FROM groups g JOIN group_members gm ON gm.group_id=g.id WHERE gm.user_id=? ORDER BY g.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// HasAttachmentAccess reports whether the user sent or received a message carrying the blob sha.
func (d *DB) HasAttachmentAccess(ctx context.Context, userID int64, sha string) (bool, error) {
	var ok bool
	err := d.sql.QueryRowContext(ctx,
		`SELECT EXISTS (
			SELECT 1 FROM attachments a JOIN messages m ON m.id=a.message_id
			WHERE a.sha256=? AND (m.sender_id=? OR EXISTS (
				SELECT 1 FROM deliveries d WHERE d.message_id=m.id AND d.user_id=?)))`,
		sha, userID, userID).Scan(&ok)
	return ok, err
}

// ClaimBlobUpload records the user's upload of the blob sha of size bytes unless that is a
// new upload that would take his pending uploads or his storage past limits; then it records
// nothing (the transaction is rolled back) and returns *store.TooManyUploadsError or
// *store.StorageQuotaError. An upload he already has a record of is always accepted.
func (d *DB) ClaimBlobUpload(ctx context.Context, userID int64, sha string, size int64, limits store.UploadLimits) error {
	err := d.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO blob_uploads (user_id, sha256, created_at, size) VALUES (?, ?, ?, ?)`,
			userID, sha, time.Now().UTC().Format(time.RFC3339), size)
		if err != nil {
			return err
		}
		added, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if added == 0 {
			// A repeated upload renews just this user's claim, even at quota.
			_, err = tx.ExecContext(ctx, `UPDATE blob_uploads SET created_at=? WHERE user_id=? AND sha256=?`,
				time.Now().UTC().Format(time.RFC3339), userID, sha)
			return err
		}
		if err := checkPendingLimit(ctx, tx, userID, limits.MaxPending); err != nil {
			return err
		}
		return checkStorageLimit(ctx, tx, userID, sha, size, limits.MaxStorage)
	})
	var (
		pending *store.TooManyUploadsError
		storage *store.StorageQuotaError
	)
	if err != nil && !errors.As(err, &pending) && !errors.As(err, &storage) {
		return fmt.Errorf("claim blob upload: %w", err)
	}
	return err
}

// checkPendingLimit refuses when the user's pending uploads, the new one included, exceed limit.
func checkPendingLimit(ctx context.Context, q queryer, userID int64, limit int) error {
	n, err := pendingUploads(ctx, q, userID)
	if err != nil {
		return err
	}
	if n > limit {
		return &store.TooManyUploadsError{Pending: n - 1, Limit: limit}
	}
	return nil
}

// checkStorageLimit refuses when the user's storage, the new upload of size bytes included,
// exceeds limit; a negative limit is no limit. Content he already sent adds nothing.
func checkStorageLimit(ctx context.Context, q queryer, userID int64, sha string, size, limit int64) error {
	if limit < 0 {
		return nil
	}
	var sent bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM attachments a JOIN messages m ON m.id=a.message_id
		WHERE a.sha256=? AND m.sender_id=?)`, sha, userID).Scan(&sent); err != nil || sent {
		return err
	}
	used, err := storageUsed(ctx, q, userID)
	if err != nil {
		return err
	}
	if used > limit {
		return &store.StorageQuotaError{Used: used - size, Size: size, Limit: limit}
	}
	return nil
}

// StorageUsed implements store.Store.
func (d *DB) StorageUsed(ctx context.Context, userID int64) (int64, error) {
	n, err := storageUsed(ctx, d.sql, userID)
	if err != nil {
		return 0, fmt.Errorf("storage used: %w", err)
	}
	return n, nil
}

// storageUsed sums, once per content, the attachments of the user's existing letters and
// his upload records not carried by any of them (pending uploads).
func storageUsed(ctx context.Context, q queryer, userID int64) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(size), 0) FROM (
			SELECT a.sha256, MAX(a.size) AS size FROM attachments a JOIN messages m ON m.id=a.message_id
			WHERE m.sender_id=? GROUP BY a.sha256
			UNION ALL
			SELECT b.sha256, b.size FROM blob_uploads b WHERE b.user_id=? AND NOT EXISTS (
				SELECT 1 FROM attachments a JOIN messages m ON m.id=a.message_id
				WHERE a.sha256=b.sha256 AND m.sender_id=b.user_id))`, userID, userID).Scan(&n)
	return n, err
}

// PendingUploads counts the user's uploads not attached to any letter he sent.
func (d *DB) PendingUploads(ctx context.Context, userID int64) (int, error) {
	n, err := pendingUploads(ctx, d.sql, userID)
	if err != nil {
		return 0, fmt.Errorf("count pending uploads: %w", err)
	}
	return n, nil
}

func pendingUploads(ctx context.Context, q queryer, userID int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM blob_uploads b WHERE b.user_id=? AND NOT EXISTS (
			SELECT 1 FROM attachments a JOIN messages m ON m.id=a.message_id
			WHERE a.sha256=b.sha256 AND m.sender_id=b.user_id)`, userID).Scan(&n)
	return n, err
}

// ForgetUploadsBefore drops every upload record made before cutoff, whether or not a letter
// carries its blob: an old upload no longer counts as pending.
func (d *DB) ForgetUploadsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM blob_uploads WHERE created_at<=?`, cutoff.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, fmt.Errorf("forget old uploads: %w", err)
	}
	return res.RowsAffected()
}

// blobUsedExpr says whether a letter carries a blob or an upload record of it is left; it takes the sha twice.
const blobUsedExpr = `(EXISTS (SELECT 1 FROM attachments WHERE sha256=?) OR EXISTS (SELECT 1 FROM blob_uploads WHERE sha256=?))`

// ForgetBlobUploads drops the upload records of the blob sha made before cutoff, whoever
// holds them and whether or not a letter carries the blob. When then no letter carries it
// and no upload record is left, it calls remove (inside the transaction, so that no new
// record can slip in between) and reports true. A blob in use with no record to drop costs
// only a read.
func (d *DB) ForgetBlobUploads(ctx context.Context, sha string, cutoff time.Time, remove func() error) (bool, error) {
	before := cutoff.UTC().Format(time.RFC3339)
	// This read only decides whether to open a write transaction, never whether to remove: the
	// transaction asks again. A blob that falls out of use right after it waits for the next gc.
	var idle bool
	if err := d.sql.QueryRowContext(ctx, `SELECT `+blobUsedExpr+`
		AND NOT EXISTS (SELECT 1 FROM blob_uploads WHERE sha256=? AND created_at<=?)`, sha, sha, sha, before).Scan(&idle); err != nil {
		return false, fmt.Errorf("forget blob %s: %w", sha, err)
	}
	if idle {
		return false, nil
	}
	var removed bool
	err := d.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM blob_uploads WHERE sha256=? AND created_at<=?`, sha, before); err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRowContext(ctx, `SELECT `+blobUsedExpr, sha, sha).Scan(&used); err != nil {
			return err
		}
		if used {
			return nil
		}
		if err := remove(); err != nil {
			return err
		}
		removed = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("forget blob %s: %w", sha, err)
	}
	return removed, nil
}

// CanAttach reports whether the user uploaded the blob sha or sent or received a letter carrying it.
func (d *DB) CanAttach(ctx context.Context, userID int64, sha string) (bool, error) {
	var uploaded bool
	err := d.sql.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM blob_uploads WHERE user_id=? AND sha256=?)`, userID, sha).Scan(&uploaded)
	if err != nil || uploaded {
		return uploaded, err
	}
	return d.HasAttachmentAccess(ctx, userID, sha)
}

// fromExpr is the SQL of a message's From: the sender's name, plus "+endpoint" when he wrote from one.
// users is the alias of the sender's users row; messages are always aliased m.
func fromExpr(users string) string {
	return users + `.name || COALESCE('` + endpointSep + `' || m.sender_endpoint, '')`
}

// nullString stores "" as NULL.
func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// groupNames returns the names of all groups.
func groupNames(ctx context.Context, q queryer) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT name FROM groups`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out[n] = true
	}
	return out, rows.Err()
}

// groupsAmong returns the recipients that are groups, in their order; nil if none.
func groupsAmong(to []string, groups map[string]bool) []string {
	var out []string
	for _, n := range to {
		if groups[n] {
			out = append(out, n)
		}
	}
	return out
}
