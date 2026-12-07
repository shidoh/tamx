package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// senderRole is what the sender is to one group.
type senderRole struct {
	admin, member, manager bool
}

// mayPost says whether a sender with role may write to a group run in mode.
func mayPost(mode model.PostMode, r senderRole) bool {
	switch {
	case r.admin, mode == model.PostAnyone:
		return true
	case mode == model.PostMembers:
		return r.member || r.manager
	default:
		return r.manager
	}
}

// postRefusal explains why a group refuses the sender.
func postRefusal(group string, mode model.PostMode) string {
	if mode == model.PostMembers {
		return "only members write to group " + group
	}
	return "only managers write to group " + group
}

// allowedRecipients checks the groups among to against their post modes. A new letter to a group
// the sender may not write to fails with store.ErrForbidden; a reply leaves such a group out, so
// answering an announcement reaches its author, and fails the same way only when nobody is left.
// Users and unknown names pass unchanged.
func allowedRecipients(ctx context.Context, q queryer, senderID int64, to []string, reply bool) ([]string, error) {
	var admin bool
	if err := q.QueryRowContext(ctx, `SELECT is_admin FROM users WHERE id=?`, senderID).Scan(&admin); err != nil {
		return nil, notFoundOr(err, "sender")
	}
	out := make([]string, 0, len(to))
	var refused error
	for _, addr := range to {
		if strings.Contains(addr, endpointSep) {
			out = append(out, addr)
			continue
		}
		mode, role, isGroup, err := groupPostRole(ctx, q, addr, senderID)
		if err != nil {
			return nil, err
		}
		role.admin = admin
		switch {
		case !isGroup, mayPost(mode, role):
			out = append(out, addr)
		default:
			refused = fmt.Errorf("%w: %s", store.ErrForbidden, postRefusal(addr, mode))
			if !reply {
				return nil, refused
			}
		}
	}
	if len(out) == 0 && refused != nil {
		return nil, refused
	}
	return out, nil
}

// groupPostRole returns the post mode of group name and the sender's place in it; isGroup is
// false when no group has that name.
func groupPostRole(ctx context.Context, q queryer, name string, senderID int64) (model.PostMode, senderRole, bool, error) {
	var (
		mode model.PostMode
		role senderRole
	)
	err := q.QueryRowContext(ctx,
		`SELECT g.post_mode,
		        EXISTS(SELECT 1 FROM group_members WHERE group_id=g.id AND user_id=?),
		        EXISTS(SELECT 1 FROM group_managers WHERE group_id=g.id AND user_id=?)
		 FROM groups g WHERE g.name=?`, senderID, senderID, name).Scan(&mode, &role.member, &role.manager)
	if errors.Is(err, sql.ErrNoRows) {
		return "", senderRole{}, false, nil
	}
	if err != nil {
		return "", senderRole{}, false, fmt.Errorf("post mode of %s: %w", name, err)
	}
	return mode, role, true, nil
}
