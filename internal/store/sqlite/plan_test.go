package sqlite

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// The inbox listing must walk the deliveries index in order, not sort in a temp b-tree.
func TestInboxListUsesIndexOrder(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me")
	for _, q := range []store.ListQuery{{}, {UnreadOnly: true}, {BeforeID: 10}, {From: "me"}} {
		sqlText, args := listSQL(u["me"], q)
		rows, err := db.sql.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+sqlText, args...)
		require.NoError(t, err)
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
			plan = append(plan, detail)
		}
		require.NoError(t, rows.Close())
		joined := strings.Join(plan, "\n")
		require.NotContains(t, joined, "TEMP B-TREE", "%+v:\n%s", q, joined)
		require.Contains(t, joined, "deliveries_user_folder", joined)
	}
}

// The all-folders listing must reach the user's deliveries and his own copies through indexes,
// not by scanning the deliveries table.
func TestAllFoldersListUsesIndexes(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "jack", "pete")
	_, err := db.sql.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<10000)
		INSERT INTO messages (thread_id, sender_id, subject, body, kind, client, recipients_json, created_at)
		SELECT i, CASE WHEN i%2 THEN ? ELSE ? END, 's', 'b', 'info', 'cli', '["jack"]', '2026-12-02T00:00:00Z' FROM n`,
		u["jack"], u["pete"])
	require.NoError(t, err)
	_, err = db.sql.ExecContext(ctx, `INSERT INTO deliveries (message_id, user_id, folder)
		SELECT id, ?, CASE WHEN id%3 THEN 'Inbox' ELSE 'Archive' END FROM messages`, u["jack"])
	require.NoError(t, err)

	for _, q := range []store.ListQuery{{Folder: model.FolderAll}, {Folder: model.FolderAll, BeforeID: 5000, Limit: 50}} {
		sqlText, args := listSQL(u["jack"], q)
		rows, err := db.sql.QueryContext(ctx, "EXPLAIN QUERY PLAN "+sqlText, args...)
		require.NoError(t, err)
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
			plan = append(plan, detail)
		}
		require.NoError(t, rows.Close())
		joined := strings.Join(plan, "\n")
		t.Logf("%+v:\n%s", q, joined)
		require.NotRegexp(t, `SCAN (dl|own|deliveries)\b`, joined)
		require.Contains(t, joined, "deliveries_user_folder", joined)
	}
}
