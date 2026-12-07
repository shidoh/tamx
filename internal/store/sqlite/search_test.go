package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func sendText(t *testing.T, db *DB, from int64, subject, body string, to ...string) model.Message {
	t.Helper()
	m, err := db.CreateMessage(context.Background(),
		store.NewMessage{SenderID: from, To: to, Subject: subject, Body: body, Kind: model.KindInfo}, nil)
	require.NoError(t, err)
	return m
}

func searchIDs(t *testing.T, db *DB, user int64, q store.ListQuery) []int64 {
	t.Helper()
	hs, err := db.ListMessages(context.Background(), user, q)
	require.NoError(t, err)
	return ids(hs)
}

func TestSearchFindsSubstringsInSubjectAndBodyOfOwnLetters(t *testing.T) {
	db, _, u := postFixture(t) // root, jack, pete, sam
	migration := sendText(t, db, u["jack"], "Миграция базы", "rollout завтра", "pete")
	report := sendText(t, db, u["pete"], "weekly report", "нужны МИГРАЦИИ схемы", "jack")
	other := sendText(t, db, u["jack"], "миграция у sam", "only for sam", "sam")

	all := store.ListQuery{Folder: model.FolderAll}
	q := all
	q.Search = "миграц"
	require.ElementsMatch(t, []int64{migration.ID, report.ID}, searchIDs(t, db, u["pete"], q),
		"case-insensitive substrings, received and sent; not letters pete never got")
	q.Search = "ROLL завтра"
	require.Equal(t, []int64{migration.ID}, searchIDs(t, db, u["pete"], q), "every word must match")
	q.Search = `"схемы"`
	require.Equal(t, []int64{report.ID}, searchIDs(t, db, u["pete"], q), "quotes are dropped, not FTS5 syntax")
	q.Search = `NOT body:схемы NEAR(x*)`
	require.Empty(t, searchIDs(t, db, u["pete"], q), "FTS5 syntax is plain text: no error, and no such text")
	q.Search = "миграц"
	q.From = "pete"
	require.Equal(t, []int64{report.ID}, searchIDs(t, db, u["pete"], q), "search combines with other filters")
	q = all
	q.Search = "sam"
	require.Equal(t, []int64{other.ID}, searchIDs(t, db, u["sam"], q))

	total, _, err := db.CountMessages(context.Background(), u["pete"], store.ListQuery{Folder: model.FolderAll, Search: "миграц"})
	require.NoError(t, err)
	require.Equal(t, 2, total, "counts follow the search")
}

func TestSearchRejectsShortWordsAndForgetsDeletedLetters(t *testing.T) {
	ctx := context.Background()
	db, root, u := postFixture(t)
	m := sendText(t, db, u["jack"], "db upgrade", "plan", "pete")

	_, err := db.ListMessages(ctx, u["pete"], store.ListQuery{Folder: model.FolderAll, Search: "db upgrade"})
	require.ErrorIs(t, err, store.ErrBadSelection)
	require.ErrorContains(t, err, "at least 3 characters")

	q := store.ListQuery{Folder: model.FolderAll, Search: "upgrade"}
	require.Equal(t, []int64{m.ID}, searchIDs(t, db, u["pete"], q))
	admin, err := db.UserByID(ctx, root)
	require.NoError(t, err)
	_, err = db.DeleteMessages(ctx, admin, store.Selection{IDs: []int64{m.ID}}, true)
	require.NoError(t, err)
	var n int
	require.NoError(t, db.sql.QueryRow(`SELECT COUNT(*) FROM messages_fts WHERE messages_fts MATCH '"upgrade"'`).Scan(&n))
	require.Zero(t, n, "the index drops a letter deleted for everyone")
}

// The migration indexes letters written before it with 'rebuild'.
func TestSearchIndexRebuildCoversOlderLetters(t *testing.T) {
	db, _, u := postFixture(t)
	m := sendText(t, db, u["jack"], "older letter", "written before the index", "pete")
	_, err := db.sql.Exec(`INSERT INTO messages_fts(messages_fts) VALUES('delete-all')`)
	require.NoError(t, err)
	q := store.ListQuery{Folder: model.FolderAll, Search: "older"}
	require.Empty(t, searchIDs(t, db, u["pete"], q))
	_, err = db.sql.Exec(`INSERT INTO messages_fts(messages_fts) VALUES('rebuild')`)
	require.NoError(t, err)
	require.Equal(t, []int64{m.ID}, searchIDs(t, db, u["pete"], q))
}
