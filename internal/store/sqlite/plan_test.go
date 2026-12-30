package sqlite

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// queryPlan returns the steps of EXPLAIN QUERY PLAN for the statement, one per line.
func queryPlan(t *testing.T, db *DB, stmt string, args ...any) string {
	t.Helper()
	rows, err := db.sql.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+stmt, args...)
	require.NoError(t, err)
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	return strings.Join(plan, "\n")
}

// The inbox listing must walk the deliveries index in order, not sort in a temp b-tree.
func TestInboxListUsesIndexOrder(t *testing.T) {
	db := openTest(t)
	u := seedUsers(t, db, "me")
	for _, q := range []store.ListQuery{{}, {UnreadOnly: true}, {BeforeID: 10}, {From: "me"}} {
		sqlText, args := listSQL(u["me"], q)
		joined := queryPlan(t, db, sqlText, args...)
		require.NotContains(t, joined, "TEMP B-TREE", "%+v:\n%s", q, joined)
		require.Contains(t, joined, "deliveries_user_folder", joined)
	}
}

// The all-folders listing must reach the user's deliveries and his own copies through indexes,
// not by scanning the deliveries table, and walk them in order instead of sorting.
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

	for _, q := range []store.ListQuery{
		{Folder: model.FolderAll},
		{Folder: model.FolderAll, BeforeID: 5000, Limit: 50},
		{Folder: model.FolderAll, UnreadOnly: true},
		{Folder: model.FolderAll, Endpoint: "cli.laptop"},
		{Folder: model.FolderAll, OpenOnly: true},
	} {
		sqlText, args := listSQL(u["jack"], q)
		joined := queryPlan(t, db, sqlText, args...)
		t.Logf("%+v:\n%s", q, joined)
		require.NotRegexp(t, `SCAN (dl|own|deliveries)\b`, joined)
		require.NotContains(t, joined, "TEMP B-TREE", joined)
		require.Contains(t, joined, "deliveries_user_message", joined)
	}
}

// Deleting a letter must find its replies and send keys through indexes, not by scanning every
// letter. The foreign keys on both columns look them up as well when the letter's row goes.
func TestPurgeLetterUsesIndexes(t *testing.T) {
	db := openTest(t)
	for stmt, index := range map[string]string{
		`UPDATE messages SET in_reply_to=NULL WHERE in_reply_to=?`: "messages_in_reply_to",
		`DELETE FROM send_keys WHERE message_id=?`:                 "send_keys_message",
	} {
		plan := queryPlan(t, db, stmt, 1)
		require.Contains(t, plan, index, "%s:\n%s", stmt, plan)
		require.NotContains(t, plan, "SCAN", "%s:\n%s", stmt, plan)
	}
}
