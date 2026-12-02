package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

func TestMoveRangeSkipsOthersLetters(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan", "petr")
	m1 := send(t, db, u["ivan"], model.KindInfo, "me")
	m2 := send(t, db, u["ivan"], model.KindInfo, "petr")
	m3 := send(t, db, u["ivan"], model.KindInfo, "me")

	moved, err := db.Move(ctx, u["me"], store.Selection{Ranges: []store.IDRange{{From: m1.ID, To: m3.ID}}}, model.FolderArchive)
	require.NoError(t, err)
	require.Equal(t, []int64{m1.ID, m3.ID}, moved)
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{}))
	require.Equal(t, []int64{m3.ID, m1.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Folder: model.FolderArchive})))
	require.Equal(t, []int64{m2.ID}, ids(inbox(t, db, u["petr"], store.ListQuery{})), "others' letters untouched")
}

func TestMoveListedIDStrict(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan", "petr")
	mine := send(t, db, u["ivan"], model.KindInfo, "me")
	theirs := send(t, db, u["ivan"], model.KindInfo, "petr")

	_, err := db.Move(ctx, u["me"], store.Selection{IDs: []int64{mine.ID, theirs.ID}}, model.FolderArchive)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Equal(t, []int64{mine.ID}, ids(inbox(t, db, u["me"], store.ListQuery{})), "nothing moved")
}

func TestSelectionValidate(t *testing.T) {
	bad := []store.Selection{
		{},
		{Ranges: []store.IDRange{{From: 5, To: 4}}},
		{Ranges: []store.IDRange{{From: 0, To: 3}}},
		{Ranges: []store.IDRange{{From: 1, To: 1001}}},
		{IDs: []int64{0}},
		{Ranges: make([]store.IDRange, store.MaxRanges+1)},
		{IDs: make([]int64, store.MaxListedIDs+1)},
	}
	for _, s := range bad {
		require.ErrorIs(t, s.Validate(), store.ErrBadSelection, "%+v", s)
	}
	require.NoError(t, store.Selection{Ranges: []store.IDRange{{From: 1, To: 1000}}}.Validate())
	require.NoError(t, store.Selection{IDs: []int64{3}}.Validate())
	many := make([]store.IDRange, store.MaxRanges)
	for i := range many {
		many[i] = store.IDRange{From: 1, To: 2}
	}
	require.NoError(t, store.Selection{Ranges: many}.Validate())
}

func moveErr(_ []int64, err error) error { return err }
