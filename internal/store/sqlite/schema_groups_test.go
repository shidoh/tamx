package sqlite

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/store"
)

func TestOpenRefusesASchemaNewerThanTheServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tamx.db")
	db, err := Open(path)
	require.NoError(t, err)
	_, err = db.sql.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1))
	require.NoError(t, err)
	require.NoError(t, db.Close())

	_, err = Open(path)
	require.Error(t, err)
	require.Contains(t, err.Error(), fmt.Sprintf("database schema %d is newer than this server (knows %d)", len(migrations)+1, len(migrations)))
}

func TestAttachLinksSkipsPairsOfUnknownGroups(t *testing.T) {
	groups := []store.Group{{Name: "backend", Managers: []string{}, Members: []string{}}}
	index := map[string]int{"backend": 0}
	attachLinks(groups, index, membership, [][2]string{{"backend", "pete"}, {"late", "jack"}})
	attachLinks(groups, index, management, [][2]string{{"late", "sam"}, {"backend", "alex"}})
	require.Equal(t, []string{"pete"}, groups[0].Members)
	require.Equal(t, []string{"alex"}, groups[0].Managers)

	require.NotPanics(t, func() { attachLinks(nil, map[string]int{}, membership, [][2]string{{"late", "jack"}}) })
}
