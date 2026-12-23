package storage

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"
)

// pagesRead is how many pages of the database read takes from an empty cache: what it costs on any machine.
func pagesRead(t *testing.T, db *sql.DB, read func(*sql.Conn) error) int {
	t.Helper()
	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	defer func() { require.NoError(t, conn.Close()) }()
	missed := func() (n int) {
		require.NoError(t, conn.Raw(func(c any) (err error) {
			n, _, err = c.(sqlite.DBStatus).Status(sqlite.DBStatusCacheMiss, true)
			return err
		}))
		return n
	}
	require.NoError(t, read(conn), "once before the count, so it holds no page of the schema")
	_, err = conn.ExecContext(t.Context(), `PRAGMA shrink_memory`)
	require.NoError(t, err)
	missed()
	require.NoError(t, read(conn))
	return missed()
}
