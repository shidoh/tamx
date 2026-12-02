package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func TestCountMatchesListing(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "jack")
	touch(t, db, u["jack"], "cli.box")
	touch(t, db, u["jack"], "hermes.box")
	var sent []model.Message
	for i := 0; i < 4; i++ {
		sent = append(sent, send(t, db, u["me"], model.KindInfo, "jack"))
	}
	sent = append(sent, sendFrom(t, db, u["me"], "", "jack+hermes.box"))
	require.NoError(t, db.MarkRead(ctx, u["jack"], sent[0].ID))
	require.NoError(t, db.MarkRead(ctx, u["jack"], sent[1].ID))

	for name, c := range map[string]struct {
		uid int64
		q   store.ListQuery
	}{
		"default":       {u["jack"], store.ListQuery{}},
		"unread":        {u["jack"], store.ListQuery{UnreadOnly: true}},
		"endpoint":      {u["jack"], store.ListQuery{Endpoint: "cli.box"}},
		"endpoint all":  {u["jack"], store.ListQuery{Endpoint: "cli.box", All: true}},
		"sent":          {u["me"], store.ListQuery{Folder: model.FolderSent}},
		"limit ignored": {u["jack"], store.ListQuery{Limit: 1, BeforeID: sent[4].ID}},
	} {
		t.Run(name, func(t *testing.T) {
			total, unread, err := db.CountMessages(ctx, c.uid, c.q)
			require.NoError(t, err)
			full := c.q
			full.Limit, full.BeforeID = 100, 0
			hs := inbox(t, db, c.uid, full)
			require.Equal(t, len(hs), total)
			wantUnread := 0
			for _, h := range hs {
				if !h.Read {
					wantUnread++
				}
			}
			require.Equal(t, wantUnread, unread)
		})
	}
}

func TestCountAllFolders(t *testing.T) {
	db, u, _ := allFoldersFixture(t)
	total, unread, err := db.CountMessages(context.Background(), u["jack"], store.ListQuery{Folder: model.FolderAll})
	require.NoError(t, err)
	require.Equal(t, 5, total)
	require.Equal(t, 3, unread, "unread deliveries only: E, B, A")
}
