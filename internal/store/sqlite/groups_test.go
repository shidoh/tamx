package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeleteGroupRemovesManagers(t *testing.T) {
	ctx := context.Background()
	db, root := adminFixture(t)
	require.NoError(t, db.AddManager(ctx, root, "backend", "jack"))
	require.NoError(t, db.DeleteGroup(ctx, root, "backend"))
	var n int
	require.NoError(t, db.sql.QueryRow(`SELECT COUNT(*) FROM group_managers`).Scan(&n))
	require.Zero(t, n)
}
