package storage

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sumsOf hashes each row's value, by the row's id: two databases with the same sums hold the same bytes.
func sumsOf(t *testing.T, db *sql.DB, idAndValue string) map[string]string {
	t.Helper()
	rows, err := db.Query(idAndValue)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	sums := map[string]string{}
	for rows.Next() {
		var id string
		var value []byte
		require.NoError(t, rows.Scan(&id, &value))
		sum := sha256.Sum256(value)
		sums[id] = hex.EncodeToString(sum[:])
	}
	require.NoError(t, rows.Err())
	return sums
}

const somePictures = `INSERT INTO users (id, login, avatar_override_url, created_at, updated_at) VALUES
	('u-1', 'alice', 'data:image/png;base64,' || hex(randomblob(300000)), 1, 1), ('u-2', 'bob', NULL, 1, 1)`

// A start that finds the disk too full must leave what the release from before can still open, and say what it takes.
func TestMigrateWithBackup_NoRoomForABulkMove_ChangesNothingAndSaysWhatItTakes(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0553")
	_, err := db.Exec(somePictures)
	require.NoError(t, err)
	held, err := readSpace(t.Context(), db)
	require.NoError(t, err)
	before := appliedMigrations(t, db)
	dir := filepath.Join(t.TempDir(), "backups")
	need := 2*(147*4096) + held.live + bulkSpare
	free := func(n int64) func(string) (int64, error) { return func(string) (int64, error) { return n, nil } }

	_, err = migrateWithBackup(db, dir, "v9.9.9", nil, free(need-1))

	require.ErrorContains(t, err, "moving its 1 MB of profile pictures takes ")
	require.ErrorContains(t, err, " MB is free. Nothing was changed: free some space and start the server again, or run the release you ran before")
	assert.Equal(t, before, appliedMigrations(t, db))
	assert.NoDirExists(t, dir, "nor is the copy begun, which would fill the disk")

	_, err = migrateWithBackup(db, dir, "v9.9.9", nil, free(need))
	require.NoError(t, err, "the room it names is enough")
}

// Half-way through an upgrade the release from before no longer opens the database, so it must not be named a way out,
// and the snapshot is there already.
func TestMigrateWithBackup_NoRoomToFinishAnInterruptedUpgrade_SaysToFinishIt(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0500")
	_, err := db.Exec(somePictures)
	require.NoError(t, err)
	dir := t.TempDir()
	_, err = snapshotBeforeUpgrade(db, dir, "v9.9.9")
	require.NoError(t, err)
	migrateUpTo(t, db, "0553")

	_, err = migrateWithBackup(db, dir, "v9.9.9", nil, func(string) (int64, error) { return 1, nil })

	require.ErrorContains(t, err, "An earlier start got part of the way; free some space and start the server again to finish")
	assert.NotContains(t, err.Error(), "the release you ran before")
}

// The page a starting server shows takes its words from here: what moves is named before the wait, not after it.
func TestMigrateWithBackup_ABulkMove_IsNamedBeforeItRuns(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0553")
	_, err := db.Exec(`INSERT INTO users (id, login, avatar_override_url, created_at, updated_at) VALUES ('u-1', 'alice', printf('%.*c', ?, 'x'), 1, 1)`, bulkSlow)
	require.NoError(t, err)
	var heard []string

	_, err = MigrateWithBackup(db, t.TempDir(), "v9.9.9", func(done, _ int, moves string) {
		var moved int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'user_pictures'`).Scan(&moved))
		if moves != "" {
			assert.Zero(t, moved)
			heard = append(heard, moves)
		}
	})

	require.NoError(t, err)
	assert.Equal(t, "65 MB of profile pictures", heard[0])
}

// A mount that can't say how much is free, or says none, is no reason to keep an instance down.
func TestMigrateWithBackup_FreeSpaceUnknown_StartsAnyway(t *testing.T) {
	t.Parallel()
	for name, free := range map[string]func(string) (int64, error){
		"unreadable": func(string) (int64, error) { return 0, os.ErrPermission },
		"none":       func(string) (int64, error) { return 0, nil },
	} {
		db := migrateBefore(t, "0553")
		_, err := db.Exec(somePictures)
		require.NoError(t, err)

		_, err = migrateWithBackup(db, t.TempDir(), "v9.9.9", nil, free)

		require.NoError(t, err, name)
		assert.Len(t, sumsOf(t, db, `SELECT user_id, picture FROM user_pictures`), 1, name)
	}
}

// What a start killed mid-snapshot left is as large as the database: counted as taken, it would have every later start
// refused for want of the room it holds.
func TestMigrateWithBackup_AnUnfinishedSnapshot_IsClearedBeforeTheDiskIsMeasured(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0553")
	_, err := db.Exec(somePictures)
	require.NoError(t, err)
	dir := t.TempDir()
	unfinished := filepath.Join(dir, "nexul-v9.9.8-20260101T000000.db.tmp")
	require.NoError(t, os.WriteFile(unfinished, []byte("cut short"), 0o600))

	_, err = migrateWithBackup(db, dir, "v9.9.9", nil, func(string) (int64, error) {
		if exists(unfinished) {
			return 1, nil
		}
		return 1 << 40, nil
	})

	require.NoError(t, err)
}

// The check adds up the files' pages, not their bytes: files of just over half a page take twice their bytes.
func TestMoving_FilesOfAnySize_CountsThePagesTheyTake(t *testing.T) {
	t.Parallel()
	for _, size := range []int{10, 2100, 6200, 10000, 140000} {
		db := migrateBefore(t, "0554")
		_, err := db.Exec(`INSERT INTO docs (id, title, body, created_at, updated_at) VALUES ('d-1', 'Spec', '', 1, 1)`)
		require.NoError(t, err)
		_, err = db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 500)
			INSERT INTO attachments (id, doc_id, name, content_type, size, data, created_at) SELECT 'a-' || i, 'd-1', 'note.md', 'text/markdown', ?1, randomblob(?1), i FROM n`, size)
		require.NoError(t, err)
		counted, err := moving(db, "0554_attachments_data_last")
		require.NoError(t, err)

		require.NoError(t, Migrate(db))

		var took int64
		require.NoError(t, db.QueryRow(`SELECT SUM(pgsize) FROM dbstat WHERE name = 'attachments'`).Scan(&took))
		assert.LessOrEqual(t, took, counted+counted/50, "files of %d bytes; the odd inner page is in the spare", size)
	}
}
