package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/model"
	"github.com/shidoh/tamx/internal/store"
)

// A letter one of my agents writes to a group I am in reaches my other endpoints, as it
// reaches every other member; the endpoint that wrote it gets no echo.
func TestGroupLetterReachesSendersOtherEndpoints(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "me"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "ivan"))
	for _, ep := range []string{"hermes.home", "cli.laptop", "claude.laptop"} {
		touch(t, db, u["me"], ep)
	}

	m := sendFrom(t, db, u["me"], "hermes.home", "backend")

	for _, ep := range []string{"cli.laptop", "claude.laptop"} {
		require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: ep})), ep)
	}
	require.Empty(t, inbox(t, db, u["me"], store.ListQuery{Endpoint: "hermes.home"}), "no echo to the writer")
	require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: "hermes.home", All: true})))
	require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["ivan"], store.ListQuery{})))
}

// Naming the writing endpoint as well asks for a copy there: nothing is hidden.
func TestGroupLetterWithOwnWritingEndpointListed(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me", "ivan")
	require.NoError(t, db.CreateGroup(ctx, 0, "backend"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "me"))
	require.NoError(t, db.AddMember(ctx, 0, "backend", "ivan"))
	touch(t, db, u["me"], "hermes.home")
	touch(t, db, u["me"], "cli.laptop")

	m := sendFrom(t, db, u["me"], "hermes.home", "backend", "me+hermes.home")

	for _, ep := range []string{"hermes.home", "cli.laptop"} {
		require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: ep})), ep)
	}
}

// The only member of a group writing to it: his other endpoints see the letter; with no
// other endpoint nobody would, so it is refused as before.
func TestGroupOfOnlySenderReachesHisOtherEndpoints(t *testing.T) {
	ctx := context.Background()
	db := openTest(t)
	u := seedUsers(t, db, "me")
	require.NoError(t, db.CreateGroup(ctx, 0, "solo"))
	require.NoError(t, db.AddMember(ctx, 0, "solo", "me"))
	touch(t, db, u["me"], "hermes.home")

	_, err := db.CreateMessage(ctx, store.NewMessage{
		SenderID: u["me"], SenderEndpoint: "hermes.home", To: []string{"solo"}, Subject: "s", Body: "b", Kind: model.KindInfo}, nil)
	require.ErrorIs(t, err, store.ErrNoRecipients, "the writing endpoint is his only one")

	touch(t, db, u["me"], "cli.laptop")
	m := sendFrom(t, db, u["me"], "hermes.home", "solo")
	require.Equal(t, []int64{m.ID}, ids(inbox(t, db, u["me"], store.ListQuery{Endpoint: "cli.laptop"})))
}
