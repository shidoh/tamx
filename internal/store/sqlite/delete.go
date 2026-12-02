package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/shidoh/tamx/internal/store"
)

// DeleteMessages implements store.Store.
func (d *DB) DeleteMessages(ctx context.Context, actor store.User, sel store.Selection, everyone bool) (store.DeleteResult, error) {
	if err := sel.Validate(); err != nil {
		return store.DeleteResult{}, err
	}
	// The same letter listed twice ("5 acme#5") is deleted once, not refused the second time.
	sel.IDs = sortedUnique(slices.Clone(sel.IDs))
	var res store.DeleteResult
	err := d.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		if everyone {
			res, err = deleteForEveryone(ctx, tx, actor, sel)
		} else {
			res, err = deleteOwnCopies(ctx, tx, actor, sel)
		}
		return err
	})
	if err != nil {
		return store.DeleteResult{}, err
	}
	res.Deleted = sortedUnique(res.Deleted)
	res.GroupOnly = sortedUnique(res.GroupOnly)
	return res, nil
}

// letterRow is what deleting needs to know about a letter.
type letterRow struct {
	id     int64
	sender string
	to     []string
}

func scanLetters(ctx context.Context, q queryer, query string, args ...any) ([]letterRow, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []letterRow
	for rows.Next() {
		var (
			l  letterRow
			to string
		)
		if err := rows.Scan(&l.id, &l.sender, &to); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(to), &l.to); err != nil {
			return nil, fmt.Errorf("recipients of message %d: %w", l.id, err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

const letterCols = `SELECT m.id, su.name, m.recipients_json FROM messages m JOIN users su ON su.id=m.sender_id `

// namesUser reports whether the recipients name the user, by name or by one of their endpoints.
func namesUser(to []string, name string) bool {
	for _, r := range to {
		if r == name || strings.HasPrefix(r, name+endpointSep) {
			return true
		}
	}
	return false
}

func deleteOwnCopies(ctx context.Context, tx *sql.Tx, actor store.User, sel store.Selection) (store.DeleteResult, error) {
	var res store.DeleteResult
	own := letterCols + `JOIN deliveries dl ON dl.message_id=m.id AND dl.user_id=? `
	for _, id := range sel.IDs {
		ls, err := scanLetters(ctx, tx, own+`WHERE m.id=?`, actor.ID, id)
		if err != nil {
			return res, err
		}
		if len(ls) == 0 {
			return res, fmt.Errorf("%w: message %d", store.ErrNotFound, id)
		}
		if !namesUser(ls[0].to, actor.Name) {
			return res, fmt.Errorf("%w: message %d came through a group", store.ErrGroupLetter, id)
		}
		if err := dropCopy(ctx, tx, actor.ID, id); err != nil {
			return res, err
		}
		res.Deleted = append(res.Deleted, id)
	}
	for _, r := range sel.Ranges {
		ls, err := scanLetters(ctx, tx, own+`WHERE m.id BETWEEN ? AND ?`, actor.ID, r.From, r.To)
		if err != nil {
			return res, err
		}
		for _, l := range ls {
			if !namesUser(l.to, actor.Name) {
				res.GroupOnly = append(res.GroupOnly, l.id)
				continue
			}
			if err := dropCopy(ctx, tx, actor.ID, l.id); err != nil {
				return res, err
			}
			res.Deleted = append(res.Deleted, l.id)
		}
	}
	return res, nil
}

func dropCopy(ctx context.Context, tx *sql.Tx, userID, id int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM deliveries WHERE message_id=? AND user_id=?`, id, userID)
	return err
}

func deleteForEveryone(ctx context.Context, tx *sql.Tx, actor store.User, sel store.Selection) (store.DeleteResult, error) {
	var res store.DeleteResult
	groups, err := groupNames(ctx, tx)
	if err != nil {
		return res, err
	}
	for _, id := range sel.IDs {
		ls, err := scanLetters(ctx, tx, letterCols+`WHERE m.id=?`, id)
		if err != nil {
			return res, err
		}
		if len(ls) == 0 {
			return res, fmt.Errorf("%w: message %d", store.ErrNotFound, id)
		}
		ok, err := mayDeleteForEveryone(ctx, tx, actor, ls[0].to, groups)
		if err != nil {
			return res, err
		}
		if !ok {
			return res, fmt.Errorf("%w: only an administrator, or a manager of every group it was written to, deletes message %d for everyone", store.ErrForbidden, id)
		}
		if err := purgeLetter(ctx, tx, actor.ID, ls[0]); err != nil {
			return res, err
		}
		res.Deleted = append(res.Deleted, id)
	}
	for _, r := range sel.Ranges {
		ls, err := scanLetters(ctx, tx, letterCols+`WHERE m.id BETWEEN ? AND ?`, r.From, r.To)
		if err != nil {
			return res, err
		}
		for _, l := range ls {
			ok, err := mayDeleteForEveryone(ctx, tx, actor, l.to, groups)
			if err != nil {
				return res, err
			}
			if !ok {
				continue
			}
			if err := purgeLetter(ctx, tx, actor.ID, l); err != nil {
				return res, err
			}
			res.Deleted = append(res.Deleted, l.id)
		}
	}
	return res, nil
}

// mayDeleteForEveryone: administrators always; others only letters written to at least one
// group, all of which they manage.
func mayDeleteForEveryone(ctx context.Context, q queryer, actor store.User, to []string, groups map[string]bool) (bool, error) {
	if actor.Admin {
		return true, nil
	}
	namedGroup := false
	for _, r := range to {
		if !groups[r] {
			continue
		}
		namedGroup = true
		var manages bool
		err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM group_managers gm JOIN groups g ON g.id=gm.group_id
			WHERE g.name=? AND gm.user_id=?)`, r, actor.ID).Scan(&manages)
		if err != nil {
			return false, err
		}
		if !manages {
			return false, nil
		}
	}
	return namedGroup, nil
}

// purgeLetter removes a letter for everyone and records it in the audit log. Replies stay and
// no longer point at it; its attachment files are left for gc.
func purgeLetter(ctx context.Context, tx *sql.Tx, actor int64, l letterRow) error {
	for _, q := range []string{
		`DELETE FROM send_keys WHERE message_id=?`,
		`DELETE FROM deliveries WHERE message_id=?`,
		`DELETE FROM attachments WHERE message_id=?`,
		`UPDATE messages SET in_reply_to=NULL WHERE in_reply_to=?`,
		`DELETE FROM messages WHERE id=?`,
	} {
		if _, err := tx.ExecContext(ctx, q, l.id); err != nil {
			return fmt.Errorf("delete message %d: %w", l.id, err)
		}
	}
	detail := "from " + l.sender + " to " + strings.Join(l.to, ", ")
	return writeAudit(ctx, tx, actor, "message.delete", strconv.FormatInt(l.id, 10), detail)
}
