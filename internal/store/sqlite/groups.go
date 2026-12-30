package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// CreateGroup adds a closed group; the name must be free among users and groups.
func (d *DB) CreateGroup(ctx context.Context, actor int64, name string) error {
	if err := model.ValidateName(name); err != nil {
		return err
	}
	return d.inTx(ctx, func(tx *sql.Tx) error {
		if err := nameFree(ctx, tx, name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO groups(name, since_message_id) VALUES (?, (SELECT COALESCE(MAX(id), 0) FROM messages))`, name); err != nil {
			return err
		}
		return writeAudit(ctx, tx, actor, "group.create", name, "")
	})
}

// DeleteGroup removes a group with its memberships and managers; sent letters keep their addresses.
func (d *DB) DeleteGroup(ctx context.Context, actor int64, name string) error {
	return d.changeGroup(ctx, actor, name, "group.delete", "", `DELETE FROM groups WHERE name=?`)
}

// SetGroupOpen opens a group to self-service joining or closes it.
func (d *DB) SetGroupOpen(ctx context.Context, actor int64, name string, open bool) error {
	return d.changeGroup(ctx, actor, name, "group.open", fmt.Sprintf("open=%t", open),
		`UPDATE groups SET is_open=? WHERE name=?`, open)
}

// SetGroupPost sets who may write to the group.
func (d *DB) SetGroupPost(ctx context.Context, actor int64, name string, mode model.PostMode) error {
	if !mode.Valid() {
		return fmt.Errorf("%w: %q (want anyone, members or announce)", model.ErrBadPostMode, mode)
	}
	return d.changeGroup(ctx, actor, name, "group.post", "post="+string(mode),
		`UPDATE groups SET post_mode=? WHERE name=?`, string(mode))
}

// SetGroupMembersHidden hides the group's member list from people outside it, or shows it again.
func (d *DB) SetGroupMembersHidden(ctx context.Context, actor int64, name string, hidden bool) error {
	return d.changeGroup(ctx, actor, name, "group.members_hidden", fmt.Sprintf("hidden=%t", hidden),
		`UPDATE groups SET members_hidden=? WHERE name=?`, hidden)
}

// changeGroup runs stmt (its last argument is the group name) and fails with ErrNotFound when no group matched.
func (d *DB) changeGroup(ctx context.Context, actor int64, name, action, detail, stmt string, args ...any) error {
	return d.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, stmt, append(args, name)...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w: group %s", store.ErrNotFound, name)
		}
		return writeAudit(ctx, tx, actor, action, name, detail)
	})
}

// link is a user-to-group relation table.
type link struct {
	table, role string
}

var (
	membership = link{table: "group_members", role: "member"}
	management = link{table: "group_managers", role: "manager"}
)

// AddMember adds a user to a group (idempotent).
func (d *DB) AddMember(ctx context.Context, actor int64, group, user string) error {
	return d.setLink(ctx, actor, membership, group, user, true)
}

// RemoveMember removes a user from a group.
func (d *DB) RemoveMember(ctx context.Context, actor int64, group, user string) error {
	return d.setLink(ctx, actor, membership, group, user, false)
}

// AddManager makes a user a manager of a group (idempotent).
func (d *DB) AddManager(ctx context.Context, actor int64, group, user string) error {
	return d.setLink(ctx, actor, management, group, user, true)
}

// RemoveManager takes the manager role of a group from a user.
func (d *DB) RemoveManager(ctx context.Context, actor int64, group, user string) error {
	return d.setLink(ctx, actor, management, group, user, false)
}

func (d *DB) setLink(ctx context.Context, actor int64, l link, group, user string, add bool) error {
	return d.inTx(ctx, func(tx *sql.Tx) error {
		gid, uid, err := lookupIDs(ctx, tx, group, user)
		if err != nil {
			return err
		}
		action := "group." + l.role + ".remove"
		stmt := `DELETE FROM ` + l.table + ` WHERE group_id=? AND user_id=?`
		if add {
			action = "group." + l.role + ".add"
			stmt = `INSERT OR IGNORE INTO ` + l.table + `(group_id, user_id) VALUES (?,?)`
		}
		res, err := tx.ExecContext(ctx, stmt, gid, uid)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 && !add {
			return fmt.Errorf("%w: %s is not a %s of %s", store.ErrNotFound, user, l.role, group)
		}
		return writeAudit(ctx, tx, actor, action, group+"/"+user, "")
	})
}

func lookupIDs(ctx context.Context, q queryer, group, user string) (gid, uid int64, err error) {
	if err = q.QueryRowContext(ctx, `SELECT id FROM groups WHERE name=?`, group).Scan(&gid); err != nil {
		return 0, 0, notFound(err, "group "+group)
	}
	if err = q.QueryRowContext(ctx, `SELECT id FROM users WHERE name=? AND deleted_at IS NULL`, user).Scan(&uid); err != nil {
		return 0, 0, notFound(err, "user "+user)
	}
	return gid, uid, nil
}

// Group returns one group with its managers and enabled members.
func (d *DB) Group(ctx context.Context, name string) (store.Group, error) {
	if name == "" { // loadGroups reads "" as "every group"
		return store.Group{}, fmt.Errorf("%w: group with an empty name", store.ErrNotFound)
	}
	gs, err := d.loadGroups(ctx, name)
	if err != nil {
		return store.Group{}, err
	}
	if len(gs) == 0 {
		return store.Group{}, fmt.Errorf("%w: group %s", store.ErrNotFound, name)
	}
	return gs[0], nil
}

// Groups lists all groups sorted by name.
func (d *DB) Groups(ctx context.Context) ([]store.Group, error) { return d.loadGroups(ctx, "") }

// loadGroups loads the group named only, or every group when only is "". The groups and their
// links are read in one transaction, so they come from one snapshot of the database.
func (d *DB) loadGroups(ctx context.Context, only string) ([]store.Group, error) {
	var out []store.Group
	err := d.inReadTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = readGroups(ctx, tx, only)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// readGroups is loadGroups on q.
func readGroups(ctx context.Context, q queryer, only string) ([]store.Group, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT name, is_open, post_mode, members_hidden FROM groups WHERE ?='' OR name=? ORDER BY name`, only, only)
	if err != nil {
		return nil, err
	}
	out := []store.Group{}
	index := map[string]int{}
	for rows.Next() {
		g := store.Group{Managers: []string{}, Members: []string{}}
		if err := rows.Scan(&g.Name, &g.Open, &g.Post, &g.MembersHidden); err != nil {
			rows.Close()
			return nil, err
		}
		index[g.Name] = len(out)
		out = append(out, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, l := range []link{management, membership} {
		pairs, err := linkNames(ctx, q, l, only)
		if err != nil {
			return nil, err
		}
		attachLinks(out, index, l, pairs)
	}
	return out, nil
}

// attachLinks adds the (group, user) pairs of relation l to the groups in out, found by name
// through index. A pair whose group is not in index is skipped, never put on another group.
func attachLinks(out []store.Group, index map[string]int, l link, pairs [][2]string) {
	for _, p := range pairs {
		i, ok := index[p[0]]
		if !ok {
			continue
		}
		g := &out[i]
		if l == management {
			g.Managers = append(g.Managers, p[1])
		} else {
			g.Members = append(g.Members, p[1])
		}
	}
}

// linkNames returns (group, user) name pairs of a relation, enabled users only, sorted.
func linkNames(ctx context.Context, q queryer, l link, only string) ([][2]string, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT g.name, u.name FROM `+l.table+` m
		 JOIN groups g ON g.id=m.group_id JOIN users u ON u.id=m.user_id
		 WHERE u.disabled=0 AND (?='' OR g.name=?) ORDER BY g.name, u.name`, only, only)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var p [2]string
		if err := rows.Scan(&p[0], &p[1]); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Directory lists enabled user names and all groups with their managers and enabled members, sorted.
func (d *DB) Directory(ctx context.Context) ([]string, []store.Group, error) {
	users, err := d.names(ctx, `SELECT name FROM users WHERE disabled=0 ORDER BY name`)
	if err != nil {
		return nil, nil, err
	}
	gs, err := d.Groups(ctx)
	if err != nil {
		return nil, nil, err
	}
	return users, gs, nil
}
