package sqlite

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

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
