package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// A letter that arrives between the listing and its counts must not make them disagree: both
// describe the same state of the mailbox.
func TestListMessagesCountedSeesOneState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tamx.db")
	db, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	other, err := Open(path) // another process writing to the same file
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Close() })
	u := seedUsers(t, db, "me", "jack")
	send(t, db, u["me"], model.KindInfo, "jack")

	db.beforeCount = func() { send(t, other, u["me"], model.KindInfo, "jack") }
	hs, total, unread, err := db.ListMessagesCounted(ctx, u["jack"], store.ListQuery{})
	require.NoError(t, err)
	require.Len(t, hs, 1)
	require.Equal(t, 1, total)
	require.Equal(t, 1, unread)

	db.beforeCount = nil
	hs, total, unread, err = db.ListMessagesCounted(ctx, u["jack"], store.ListQuery{Limit: 1})
	require.NoError(t, err)
	require.Len(t, hs, 1)
	require.Equal(t, 2, total, "counts ignore the limit")
	require.Equal(t, 2, unread)
}
