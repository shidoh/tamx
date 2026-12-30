package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func validateRule(r model.Rule) error {
	if r.Act.Ignore {
		if r.Act.Folder != "" || r.Act.MarkRead {
			return fmt.Errorf("%w: ignore excludes folder and mark_read", store.ErrBadRule)
		}
	} else if err := model.ValidateFolder(r.Act.Folder); err != nil {
		return err
	}
	if r.Cond.Kind != "" && !r.Cond.Kind.Valid() {
		return fmt.Errorf("%w: kind %q", store.ErrBadRule, r.Cond.Kind)
	}
	if r.Cond == (model.Condition{}) {
		return fmt.Errorf("%w: empty condition", store.ErrBadRule)
	}
	if utf8.RuneCountInString(r.Cond.SubjectContains) > store.MaxRuleSubjectRunes {
		return fmt.Errorf("%w: subject_contains must be at most %d characters", store.ErrBadRule, store.MaxRuleSubjectRunes)
	}
	for _, n := range ruleNames(r.Cond) {
		if err := model.ValidateName(n); err != nil {
			return err
		}
	}
	return nil
}

// ruleNames returns the user or group names a condition refers to; To "me" is not a name.
func ruleNames(c model.Condition) []string {
	var out []string
	if c.From != "" {
		out = append(out, c.From)
	}
	if c.To != "" && c.To != model.ConditionToMe {
		out = append(out, c.To)
	}
	return out
}

// checkRuleNames fails with UnknownRecipientsError when a name is neither an enabled user nor a
// group whose members userID may see. A rule on a group files letters by their sender's
// membership, so on a group with hidden members it would tell an outsider who is in it.
func checkRuleNames(ctx context.Context, q queryer, userID int64, c model.Condition) error {
	var unknown []string
	for _, n := range ruleNames(c) {
		var ok bool
		err := q.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM users WHERE name=? AND disabled=0)
			 OR EXISTS (SELECT 1 FROM groups g WHERE g.name=? AND (g.members_hidden=0
			   OR EXISTS (SELECT 1 FROM users WHERE id=? AND is_admin=1)
			   OR EXISTS (SELECT 1 FROM group_members WHERE group_id=g.id AND user_id=?)
			   OR EXISTS (SELECT 1 FROM group_managers WHERE group_id=g.id AND user_id=?)))`,
			n, n, userID, userID, userID).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		return store.NewUnknownRecipientsError(unknown)
	}
	return nil
}

// loadRules returns the user's filing rules ordered by position; it runs inside CreateMessage's transaction.
func loadRules(ctx context.Context, q queryer, userID int64) ([]model.Rule, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, position, cond_json, action_json FROM rules WHERE user_id=? ORDER BY position, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Rule
	for rows.Next() {
		var r model.Rule
		var cond, act string
		if err := rows.Scan(&r.ID, &r.Position, &cond, &act); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(cond), &r.Cond); err != nil {
			return nil, fmt.Errorf("rule %d condition: %w", r.ID, err)
		}
		if err := json.Unmarshal([]byte(act), &r.Act); err != nil {
			return nil, fmt.Errorf("rule %d action: %w", r.ID, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListRules returns the user's rules in evaluation order.
func (d *DB) ListRules(ctx context.Context, userID int64) ([]model.Rule, error) {
	return loadRules(ctx, d.sql, userID)
}

// GroupsOf returns the names of the groups the named user belongs to.
func (d *DB) GroupsOf(ctx context.Context, userName string) ([]string, error) {
	var id int64
	err := d.sql.QueryRowContext(ctx, `SELECT id FROM users WHERE name=? AND deleted_at IS NULL`, userName).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: user %q", store.ErrNotFound, userName)
	}
	if err != nil {
		return nil, err
	}
	return groupNamesOf(ctx, d.sql, id)
}

// checkRuleRoom fails with store.ErrConflict when the user has no room for one more rule. It
// runs in the transaction that adds the rule, so parallel adds cannot pass the cap.
func checkRuleRoom(ctx context.Context, q queryer, userID int64) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM rules WHERE user_id=?`, userID).Scan(&n); err != nil {
		return fmt.Errorf("count rules: %w", err)
	}
	if n >= store.MaxRulesPerUser {
		return fmt.Errorf("%w: at most %d rules per user; remove one before adding another",
			store.ErrConflict, store.MaxRulesPerUser)
	}
	return nil
}

// AddRule validates and stores a rule; Position 0 appends it after the existing ones.
func (d *DB) AddRule(ctx context.Context, userID int64, r model.Rule) (model.Rule, error) {
	if err := validateRule(r); err != nil {
		return model.Rule{}, err
	}
	cond, err := json.Marshal(r.Cond)
	if err != nil {
		return model.Rule{}, err
	}
	act, err := json.Marshal(r.Act)
	if err != nil {
		return model.Rule{}, err
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return model.Rule{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := checkRuleRoom(ctx, tx, userID); err != nil {
		return model.Rule{}, err
	}
	if err := checkRuleNames(ctx, tx, userID, r.Cond); err != nil {
		return model.Rule{}, err
	}
	if r.Position == 0 {
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(position),0)+1 FROM rules WHERE user_id=?`, userID).Scan(&r.Position); err != nil {
			return model.Rule{}, err
		}
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO rules(user_id, position, cond_json, action_json) VALUES(?,?,?,?)`,
		userID, r.Position, string(cond), string(act))
	if err != nil {
		return model.Rule{}, err
	}
	if r.ID, err = res.LastInsertId(); err != nil {
		return model.Rule{}, err
	}
	return r, tx.Commit()
}

// DeleteRule removes the user's rule; a missing or foreign rule is ErrNotFound.
func (d *DB) DeleteRule(ctx context.Context, userID, id int64) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM rules WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: rule %d", store.ErrNotFound, id)
	}
	return nil
}
