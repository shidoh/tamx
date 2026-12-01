package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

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
	threadID, to, err := replyContext(ctx, tx, m, sender)
	if err != nil {
		return model.Message{}, err
	}
	if len(to) == 0 {
		return model.Message{}, store.ErrNoRecipients
	}
	deliveries, unknown, err := resolveDeliveries(ctx, tx, to, m.SenderID)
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

	msg := model.Message{
		InReplyTo: m.InReplyTo, From: sender, To: to, Subject: m.Subject, Body: m.Body,
		Kind: m.Kind, Client: m.Client, Attachments: m.Attachments, CreatedAt: time.Now().UTC(),
	}
	if err := insertMessage(ctx, tx, &msg, m.SenderID, threadID); err != nil {
		return model.Message{}, err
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
		folder := act.Folder
		if model.ValidateFolder(folder) != nil {
			folder = model.FolderInbox
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO deliveries(message_id, user_id, folder, is_read, target_endpoint) VALUES (?,?,?,?,?)`,
			msg.ID, uid, folder, act.MarkRead, sql.NullString{String: dl.target, Valid: dl.target != ""}); err != nil {
			return model.Message{}, err
		}
	}
	return msg, tx.Commit()
}

// replyContext returns the thread (0 for a new root) and the recipient names of the message.
func replyContext(ctx context.Context, tx *sql.Tx, m store.NewMessage, sender string) (int64, []string, error) {
	if m.InReplyTo == nil {
		return 0, m.To, nil
	}
	orig, err := loadMessage(ctx, tx, m.SenderID, *m.InReplyTo)
	if err != nil {
		return 0, nil, err
	}
	candidates := []string{orig.From}
	if m.ReplyAll || orig.From == sender {
		// Replying to one's own message has no one else to answer, so it goes to the original recipients.
		candidates = append(candidates, orig.To...)
	}
	seen := map[string]bool{sender: true}
	var to []string
	for _, n := range candidates {
		if !seen[n] {
			seen[n] = true
			to = append(to, n)
		}
	}
	return orig.ThreadID, to, nil
}

func insertMessage(ctx context.Context, tx *sql.Tx, msg *model.Message, senderID, threadID int64) error {
	rj, err := json.Marshal(msg.To)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO messages(thread_id, in_reply_to, sender_id, subject, body, kind, client, recipients_json, created_at)
		 VALUES (?,?,?,?,?,?,?,?,?)`,
		threadID, msg.InReplyTo, senderID, msg.Subject, msg.Body, string(msg.Kind), msg.Client, string(rj),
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
		`SELECT m.id, m.thread_id, m.in_reply_to, u.name, m.subject, m.body, m.kind, m.client, m.recipients_json, m.created_at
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

// ListMessages lists headers newest first.
func (d *DB) ListMessages(ctx context.Context, userID int64, q store.ListQuery) ([]store.Header, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultListLimit
	}
	if limit > maxListLimit {
		limit = maxListLimit
	}
	folder := q.Folder
	if folder == "" {
		folder = model.FolderInbox
	}

	const cols = `SELECT m.id, m.thread_id, su.name, m.subject, m.kind, %s, %s,
		(SELECT COUNT(*) FROM attachments a WHERE a.message_id=m.id), m.created_at
		FROM messages m JOIN users su ON su.id=m.sender_id `
	var (
		sb   strings.Builder
		args []any
	)
	if q.Awaiting || folder == model.FolderSent {
		folderExpr := `'` + model.FolderSent + `'`
		fmt.Fprintf(&sb, cols, "1", folderExpr)
		sb.WriteString(`WHERE m.sender_id=?`)
		args = append(args, userID)
		if q.Awaiting {
			// A request awaits an answer from someone else; letters only to oneself never do.
			sb.WriteString(` AND m.kind='request' AND NOT EXISTS (
				SELECT 1 FROM messages r WHERE r.thread_id=m.thread_id AND r.id>m.id AND r.sender_id<>m.sender_id)
				AND EXISTS (SELECT 1 FROM json_each(m.recipients_json) j
					WHERE j.value<>su.name AND substr(j.value, 1, length(su.name)+1)<>su.name||'+')`)
		}
	} else {
		fmt.Fprintf(&sb, cols, "dl.is_read", "dl.folder")
		sb.WriteString(`JOIN deliveries dl ON dl.message_id=m.id WHERE dl.user_id=? AND dl.folder=?`)
		args = append(args, userID, folder)
		if q.UnreadOnly {
			sb.WriteString(` AND dl.is_read=0`)
		}
		if q.Endpoint != "" && !q.All {
			sb.WriteString(` AND (dl.target_endpoint IS NULL OR dl.target_endpoint=?)`)
			args = append(args, q.Endpoint)
		}
	}
	if q.From != "" {
		sb.WriteString(` AND su.name=?`)
		args = append(args, q.From)
	}
	if q.BeforeID > 0 {
		sb.WriteString(` AND m.id<?`)
		args = append(args, q.BeforeID)
	}
	sb.WriteString(` ORDER BY m.id DESC LIMIT ?`)
	args = append(args, limit)

	rows, err := d.sql.QueryContext(ctx, sb.String(), args...)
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
		)
		if err := rows.Scan(&h.ID, &h.ThreadID, &h.From, &h.Subject, &kind, &h.Read, &h.Folder,
			&h.AttachmentCount, &created); err != nil {
			return nil, err
		}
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
func (d *DB) Move(ctx context.Context, userID int64, ids []int64, folder string) error {
	if err := model.ValidateFolder(folder); err != nil {
		return err
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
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
	}
	return tx.Commit()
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
