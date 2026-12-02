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
	u := seedUsers(t, db, "me", "jack")
	for i := 0; i < 20; i++ {
		_, err := db.TouchEndpoint(ctx, u["me"], fmt.Sprintf("cli.m%d", i))
		require.NoError(t, err)
	}
	// cli.m3 is the one seen least recently.
	_, err := db.sql.Exec(`UPDATE endpoints SET last_seen=? WHERE name='cli.m3'`,
		time.Now().UTC().Add(-time.Hour).Format(time.RFC3339))
	require.NoError(t, err)
	evicted, err := db.TouchEndpoint(ctx, u["me"], "cli.m20")
	require.NoError(t, err, "the cap never fails a visit")
	require.Equal(t, "cli.m3", evicted)
	eps, err := db.Endpoints(ctx)
	require.NoError(t, err)
	require.Len(t, eps["me"], 20)
	require.NotContains(t, eps["me"], "cli.m3")

	evicted, err = db.TouchEndpoint(ctx, u["me"], "cli.m5")
	require.NoError(t, err)
	require.Empty(t, evicted, "a known endpoint evicts nothing")
	evicted, err = db.TouchEndpoint(ctx, u["jack"], "cli.m20")
	require.NoError(t, err)
	require.Empty(t, evicted, "the cap is per user")

	require.NoError(t, db.RemoveEndpoint(ctx, u["jack"], "me", "cli.m5"))
	err = db.RemoveEndpoint(ctx, u["jack"], "me", "cli.nope")
	require.True(t, errors.Is(err, store.ErrNotFound), "got %v", err)
	entries, err := db.Audit(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "user.endpoint_remove", entries[0].Action)
}

func TestLastSeenThrottled(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me")
	_, err := db.TouchEndpoint(ctx, u["me"], "cli.laptop")
	require.NoError(t, err)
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
	_, err = db.TouchEndpoint(ctx, u["me"], "cli.laptop")
	require.NoError(t, err)
	require.Equal(t, recent, get(), "a visit within a minute does not write")
	old := set(90 * time.Second)
	_, err = db.TouchEndpoint(ctx, u["me"], "cli.laptop")
	require.NoError(t, err)
	require.NotEqual(t, old, get())
}
