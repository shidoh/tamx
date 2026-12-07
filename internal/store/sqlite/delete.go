package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/shidoh/tamx/internal/model"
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
			res, err = deleteForEveryone(ctx, tx, actor, sel, d.team)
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

func deleteForEveryone(ctx context.Context, tx *sql.Tx, actor store.User, sel store.Selection, team string) (store.DeleteResult, error) {
	var res store.DeleteResult
	scope, err := loadDeleteScope(ctx, tx, actor)
	if err != nil {
		return res, err
	}
	for _, id := range sel.IDs {
		ls, err := scanLetters(ctx, tx, letterCols+`WHERE m.id=?`, id)
		if err != nil {
			return res, err
		}
		known := len(ls) > 0
		if known {
			if known, err = scope.mayKnow(ctx, tx, ls[0]); err != nil {
				return res, err
			}
		}
		if !known {
			return res, fmt.Errorf("%w: message %d", store.ErrNotFound, id)
		}
		why := scope.whyNot(ls[0])
		if why != "" {
			return res, fmt.Errorf("%w: message %d %s; only an administrator deletes it for everyone", store.ErrForbidden, id, why)
		}
		if err := purgeLetter(ctx, tx, actor.ID, team, ls[0]); err != nil {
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
			known, err := scope.mayKnow(ctx, tx, l)
			if err != nil {
				return res, err
			}
			if !known || scope.whyNot(l) != "" {
				continue
			}
			if err := purgeLetter(ctx, tx, actor.ID, team, l); err != nil {
				return res, err
			}
			res.Deleted = append(res.Deleted, l.id)
		}
	}
	return res, nil
}

// deleteScope is what deciding "may the actor delete this letter for everyone" needs.
type deleteScope struct {
	actor   store.User
	groups  map[string]bool  // every group name
	managed map[string]int64 // groups the actor manages: name -> since_message_id
}

func loadDeleteScope(ctx context.Context, q queryer, actor store.User) (deleteScope, error) {
	sc := deleteScope{actor: actor}
	if actor.Admin {
		return sc, nil
	}
	var err error
	if sc.groups, err = groupNames(ctx, q); err != nil {
		return sc, fmt.Errorf("load groups: %w", err)
	}
	if sc.managed, err = managedGroups(ctx, q, actor.ID); err != nil {
		return sc, fmt.Errorf("load managed groups: %w", err)
	}
	return sc, nil
}

func managedGroups(ctx context.Context, q queryer, userID int64) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT g.name, g.since_message_id FROM groups g
		JOIN group_managers gm ON gm.group_id=g.id WHERE gm.user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var (
			name  string
			since int64
		)
		if err := rows.Scan(&name, &since); err != nil {
			return nil, err
		}
		out[name] = since
	}
	return out, rows.Err()
}

// mayKnow says whether the actor may learn anything about the letter: an administrator always,
// anyone else only for a letter they sent or have a copy of. A letter they may not know is
// answered as if it did not exist, so its recipients never show in an error.
func (sc deleteScope) mayKnow(ctx context.Context, q queryer, l letterRow) (bool, error) {
	if sc.actor.Admin {
		return true, nil
	}
	has, err := holdsLetter(ctx, q, sc.actor, l)
	if err != nil {
		return false, fmt.Errorf("check copy of message %d: %w", l.id, err)
	}
	return has, nil
}

// whyNot says why the actor may not delete a letter they may know for everyone, or "" when they
// may. Administrators delete any letter. A manager deletes a letter that was written only to
// groups they manage, as those groups are now, and to themselves.
func (sc deleteScope) whyNot(l letterRow) string {
	if sc.actor.Admin {
		return ""
	}
	return sc.foreignRecipient(l)
}

// foreignRecipient names the first recipient outside the actor's authority, or "" if none.
func (sc deleteScope) foreignRecipient(l letterRow) string {
	toGroup := false
	for _, r := range l.to {
		since, manages := sc.managed[r]
		switch {
		case manages && l.id <= since:
			return "was written to an earlier group named " + r
		case manages:
			toGroup = true
		case sc.groups[r]:
			return "was also sent to " + r + ", a group you do not manage"
		case namesUser([]string{r}, sc.actor.Name):
			// a letter to the manager himself does not widen whom deleting affects
		default:
			return "was also sent to " + r
		}
	}
	if !toGroup {
		return "was not written to a group you manage"
	}
	return ""
}

// holdsLetter reports whether the user sent the letter or has a copy of it.
func holdsLetter(ctx context.Context, q queryer, u store.User, l letterRow) (bool, error) {
	if l.sender == u.Name {
		return true, nil
	}
	var has bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM deliveries WHERE message_id=? AND user_id=?)`,
		l.id, u.ID).Scan(&has)
	return has, err
}

// purgeLetter removes a letter for everyone and records it in the audit log. Replies stay and
// no longer point at it; its attachment files are left for gc.
func purgeLetter(ctx context.Context, tx *sql.Tx, actor int64, team string, l letterRow) error {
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
	return writeAudit(ctx, tx, actor, "message.delete", letterNumber(team, l.id), detail)
}

// letterNumber names a letter as "<team>#<id>", or by its bare id when the team is unknown.
func letterNumber(team string, id int64) string {
	if team == "" {
		return strconv.FormatInt(id, 10)
	}
	return model.MessageRef{Team: team, ID: id}.String()
}
