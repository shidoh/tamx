package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shidoh/tamx/internal/store"
)

// endpointSep separates a person's name from an endpoint in a stored address ("name+harness.machine").
const endpointSep = "+"

const (
	// MaxEndpointsPerUser caps the endpoints one user keeps: every harness on every machine
	// is one, and each is a row and a line in the directory. A new one past the cap replaces
	// the one seen least recently.
	MaxEndpointsPerUser = 20
	// lastSeenResolution is how stale last_seen may get before a visit rewrites it, so
	// that not every request is a write.
	lastSeenResolution = time.Minute
)

// TouchEndpoint records that the user is active at the endpoint: a known endpoint gets a fresh
// last_seen (at most once a minute), a new one is added. When the user already has
// MaxEndpointsPerUser, the endpoint seen least recently makes room and is returned as evicted.
func (d *DB) TouchEndpoint(ctx context.Context, userID int64, endpoint string) (evicted string, err error) {
	now := time.Now().UTC()
	// Every request comes here and most find nothing to write: a plain read first keeps them
	// from taking the write lock.
	if _, fresh, err := endpointSeen(ctx, d.sql, userID, endpoint, now); err != nil {
		return "", fmt.Errorf("touch endpoint %s: %w", endpoint, err)
	} else if fresh {
		return "", nil
	}
	err = d.inTx(ctx, func(tx *sql.Tx) error {
		known, fresh, err := endpointSeen(ctx, tx, userID, endpoint, now)
		if err != nil || fresh {
			return err
		}
		if known {
			_, err = tx.ExecContext(ctx, `UPDATE endpoints SET last_seen=? WHERE user_id=? AND name=?`,
				now.Format(time.RFC3339), userID, endpoint)
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM endpoints WHERE user_id=?`, userID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxEndpointsPerUser {
			if evicted, err = evictOldestEndpoint(ctx, tx, userID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO endpoints(user_id, name, last_seen) VALUES (?,?,?)`,
			userID, endpoint, now.Format(time.RFC3339))
		return err
	})
	if err != nil {
		return "", fmt.Errorf("touch endpoint %s: %w", endpoint, err)
	}
	return evicted, nil
}

// endpointSeen reports whether the user has the endpoint and whether its last_seen is recent
// enough at now to leave as it is.
func endpointSeen(ctx context.Context, q queryer, userID int64, endpoint string, now time.Time) (known, fresh bool, err error) {
	var seen string
	err = q.QueryRowContext(ctx, `SELECT last_seen FROM endpoints WHERE user_id=? AND name=?`, userID, endpoint).Scan(&seen)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	t, err := time.Parse(time.RFC3339, seen)
	return true, err == nil && now.Sub(t) < lastSeenResolution, nil // an unreadable time is rewritten
}

// evictOldestEndpoint removes the user's endpoint seen least recently and returns its name.
func evictOldestEndpoint(ctx context.Context, tx *sql.Tx, userID int64) (string, error) {
	var name string
	if err := tx.QueryRowContext(ctx,
		`SELECT name FROM endpoints WHERE user_id=? ORDER BY last_seen, name LIMIT 1`, userID).Scan(&name); err != nil {
		return "", err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM endpoints WHERE user_id=? AND name=?`, userID, name)
	return name, err
}

// RemoveEndpoint forgets an endpoint of the user; letters already targeted at it stay.
func (d *DB) RemoveEndpoint(ctx context.Context, actor int64, name, endpoint string) error {
	return d.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`DELETE FROM endpoints WHERE name=? AND user_id=(SELECT id FROM users WHERE name=?)`, endpoint, name)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: endpoint %s of user %s", store.ErrNotFound, endpoint, name)
		}
		return writeAudit(ctx, tx, actor, "user.endpoint_remove", name, endpoint)
	})
}

// Endpoints lists the known endpoints of every enabled user that has any, sorted by name.
func (d *DB) Endpoints(ctx context.Context) (map[string][]string, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT u.name, e.name FROM endpoints e JOIN users u ON u.id=e.user_id
		 WHERE u.disabled=0 ORDER BY u.name, e.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var user, ep string
		if err := rows.Scan(&user, &ep); err != nil {
			return nil, err
		}
		out[user] = append(out[user], ep)
	}
	return out, rows.Err()
}

// delivery is one copy of a message for one user; target is the endpoint it is meant for ("" = every endpoint),
// except is an endpoint it is hidden at ("" = none).
type delivery struct {
	userID int64
	target string
	except string
}

// reach records how a message addresses one user.
type reach struct {
	personal, group bool
	endpoints       []string
}

// resolveDeliveries turns recipient addresses (name, group or name+endpoint) into deliveries, in first-seen order.
// A user addressed through exactly one endpoint, and in no other way, gets a copy targeted at it.
// The sender gets a copy when addressed personally or through one of his endpoints. Through a group he
// gets one for his other endpoints only, hidden at senderEndpoint, and only if he has another endpoint.
func resolveDeliveries(ctx context.Context, q queryer, names []string, senderID int64, senderEndpoint string) ([]delivery, []string, error) {
	var (
		order   []int64
		unknown []string
	)
	reaches := map[int64]*reach{}
	get := func(uid int64) *reach {
		if reaches[uid] == nil {
			reaches[uid] = &reach{}
			order = append(order, uid)
		}
		return reaches[uid]
	}
	for _, name := range names {
		base, endpoint, hasEndpoint := strings.Cut(name, endpointSep)
		uid, isUser, err := userIDByName(ctx, q, base)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case hasEndpoint:
			ok := isUser
			if ok {
				if ok, err = endpointExists(ctx, q, uid, endpoint); err != nil {
					return nil, nil, err
				}
			}
			if !ok {
				unknown = append(unknown, name)
				continue
			}
			r := get(uid)
			if !slices.Contains(r.endpoints, endpoint) {
				r.endpoints = append(r.endpoints, endpoint)
			}
		case isUser:
			get(uid).personal = true
		default:
			members, found, err := groupMembersByName(ctx, q, base)
			if err != nil {
				return nil, nil, err
			}
			if !found {
				unknown = append(unknown, name)
				continue
			}
			for _, m := range members {
				get(m).group = true
			}
		}
	}
	out := make([]delivery, 0, len(order))
	for _, uid := range order {
		r := reaches[uid]
		d := delivery{userID: uid}
		if uid == senderID && r.group && !r.personal && !slices.Contains(r.endpoints, senderEndpoint) {
			others, err := hasOtherEndpoint(ctx, q, uid, senderEndpoint)
			if err != nil {
				return nil, nil, err
			}
			if others {
				d.except = senderEndpoint
				r = &reach{personal: true}
			} else {
				r = &reach{endpoints: r.endpoints}
			}
		}
		broad := r.personal || r.group
		if !broad && len(r.endpoints) == 0 {
			continue
		}
		if !broad && len(r.endpoints) == 1 {
			d.target = r.endpoints[0]
		}
		out = append(out, d)
	}
	return out, unknown, nil
}

// hasOtherEndpoint reports whether the user has an endpoint besides except; an empty except
// (a client that names no endpoint) never counts, so its group letters give the sender no copy.
func hasOtherEndpoint(ctx context.Context, q queryer, uid int64, except string) (bool, error) {
	if except == "" {
		return false, nil
	}
	var ok bool
	err := q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM endpoints WHERE user_id=? AND name<>?)`, uid, except).Scan(&ok)
	return ok, err
}

// userIDByName finds an enabled user; a disabled one counts as unknown.
func userIDByName(ctx context.Context, q queryer, name string) (int64, bool, error) {
	var uid int64
	err := q.QueryRowContext(ctx, `SELECT id FROM users WHERE name=? AND disabled=0`, name).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return uid, err == nil, err
}

func endpointExists(ctx context.Context, q queryer, uid int64, endpoint string) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM endpoints WHERE user_id=? AND name=?)`, uid, endpoint).Scan(&ok)
	return ok, err
}

func groupMembersByName(ctx context.Context, q queryer, name string) ([]int64, bool, error) {
	var gid int64
	err := q.QueryRowContext(ctx, `SELECT id FROM groups WHERE name=?`, name).Scan(&gid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	members, err := groupMemberIDs(ctx, q, gid)
	return members, true, err
}
