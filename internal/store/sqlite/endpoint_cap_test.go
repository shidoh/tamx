package sqlite

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/store"
)

func TestEndpointCap(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	for i := 0; i < 20; i++ {
		require.NoError(t, db.TouchEndpoint(ctx, u["me"], fmt.Sprintf("cli.m%d", i)))
	}
	err := db.TouchEndpoint(ctx, u["me"], "cli.m20")
	require.True(t, errors.Is(err, store.ErrTooManyEndpoints), "got %v", err)
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.m3"), "a known endpoint still works")
	require.NoError(t, db.TouchEndpoint(ctx, u["ivan"], "cli.m20"), "the cap is per user")

	require.NoError(t, db.RemoveEndpoint(ctx, u["ivan"], "me", "cli.m3"))
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.m20"))
	err = db.RemoveEndpoint(ctx, u["ivan"], "me", "cli.nope")
	require.True(t, errors.Is(err, store.ErrNotFound), "got %v", err)
	entries, err := db.Audit(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "user.endpoint_remove", entries[0].Action)
}

func TestLastSeenThrottled(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me")
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.laptop"))
	set := func(ago time.Duration) string {
		v := time.Now().UTC().Add(-ago).Format(time.RFC3339)
		_, err := db.sql.Exec(`UPDATE endpoints SET last_seen=?`, v)
		require.NoError(t, err)
		return v
	}
	get := func() string {
		var v string
		require.NoError(t, db.sql.QueryRow(`SELECT last_seen FROM endpoints`).Scan(&v))
		return v
	}
	recent := set(30 * time.Second)
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.laptop"))
	require.Equal(t, recent, get(), "a visit within a minute does not write")
	old := set(90 * time.Second)
	require.NoError(t, db.TouchEndpoint(ctx, u["me"], "cli.laptop"))
	require.NotEqual(t, old, get())
}
