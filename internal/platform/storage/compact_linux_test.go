package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SQLite deletes a temporary file as soon as it has it open, so only the open files say where it was made.
func TestTempFolder_TakesSQLitesTemporaryFilesUntilItIsTakenBack(t *testing.T) {
	db, _ := roomy(t, 1, 0)
	dir := filepath.Join(t.TempDir(), "it's here")
	require.NoError(t, os.Mkdir(dir, 0o700))
	inDir := func() int {
		conn, err := db.Conn(t.Context())
		require.NoError(t, err)
		defer func() {
			_, err := conn.ExecContext(t.Context(), `DROP TABLE spill`)
			assert.NoError(t, err)
			assert.NoError(t, conn.Close())
		}()
		_, err = conn.ExecContext(t.Context(), `PRAGMA temp_store = FILE; PRAGMA temp.cache_size = 1; CREATE TEMP TABLE spill AS SELECT b FROM kept`)
		require.NoError(t, err)
		fds, err := os.ReadDir("/proc/self/fd")
		require.NoError(t, err)
		n := 0
		for _, fd := range fds {
			if to, err := os.Readlink("/proc/self/fd/" + fd.Name()); err == nil && strings.HasPrefix(to, dir+"/") {
				n++
			}
		}
		return n
	}

	require.NoError(t, tempFolder(t.Context(), db, dir))
	assert.Positive(t, inDir())
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, left, "nothing a kill could leave")

	require.NoError(t, tempFolder(t.Context(), db, ""))
	db.SetMaxIdleConns(0) // a connection keeps the file it has
	assert.Zero(t, inDir())
}
