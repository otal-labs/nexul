package testutil

import (
	"context"
	"strings"
	"sync"

	"modernc.org/sqlite"
)

var unsynced sync.Map

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := strings.Cut(dsn, "?")
		if _, ok := unsynced.Load(path); !ok {
			return nil
		}
		_, err := conn.ExecContext(context.Background(), `PRAGMA synchronous = OFF`, nil)
		return err
	})
}

// Unsynced opens the database at path without fsync from here on, in this process: a test's copy need not outlive a power
// cut, and waiting for the disk was most of what a database test took. A test of what is on disk opens its own path.
func Unsynced(path string) { unsynced.Store(path, true) }
