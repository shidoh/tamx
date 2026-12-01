package sqlite

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConcurrentOpensMigrateOnce(t *testing.T) {
	for round := 0; round < 5; round++ {
		path := filepath.Join(t.TempDir(), "tamx.db")
		const n = 4
		var wg sync.WaitGroup
		errs := make([]error, n)
		dbs := make([]*DB, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				dbs[i], errs[i] = Open(path)
			}()
		}
		wg.Wait()
		for i := 0; i < n; i++ {
			require.NoError(t, errs[i], "open %d in round %d", i, round)
			var v int
			require.NoError(t, dbs[i].sql.QueryRow(`PRAGMA user_version`).Scan(&v))
			require.Equal(t, len(migrations), v)
			require.NoError(t, dbs[i].Close())
		}
	}
}
