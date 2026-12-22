package storage

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// roomy is an up-to-date database holding live MB in one table, with free MB of free pages beside it.
func roomy(t *testing.T, live, free int) (db *sql.DB, path string) {
	t.Helper()
	db = freshDB(t)
	for table, mb := range map[string]int{"kept": live, "purged": free} {
		_, err := db.Exec(`CREATE TABLE ` + table + ` (b BLOB)`)
		require.NoError(t, err)
		_, err = db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) INSERT INTO `+table+` SELECT zeroblob(1048576) FROM n`, mb)
		require.NoError(t, err)
	}
	_, err := db.Exec(`DROP TABLE purged; PRAGMA wal_checkpoint(TRUNCATE)`)
	require.NoError(t, err)
	return db, dbFile(t, db)
}

// giveUpSoon has db wait a moment for another program's lock instead of the five seconds it is opened with.
func giveUpSoon(t *testing.T, db *sql.DB) {
	t.Helper()
	db.SetMaxIdleConns(0) // the connections open now keep their old wait
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	_, err := db.Exec(`PRAGMA busy_timeout = 100`)
	require.NoError(t, err)
}

// startOver runs c as a start does and returns whether it began and what it logged.
func startOver(t *testing.T, c compaction, db *sql.DB, path string, upgraded bool) (began bool, logs string) {
	t.Helper()
	var out bytes.Buffer
	c.atStart(t.Context(), db, path, upgraded, func() { began = true }, slog.New(slog.NewTextHandler(&out, nil)))
	return began, out.String()
}

func worthCompacting(t *testing.T, c compaction, db *sql.DB) bool {
	t.Helper()
	s, err := readSpace(t.Context(), db)
	require.NoError(t, err)
	return c.worthIt(s)
}

func TestCompactAtStart_GivesAPurgesSpaceBackOnce(t *testing.T) {
	small := smallCompactionOf(1 << 20)
	db, path := roomy(t, 1, 8)
	require.True(t, worthCompacting(t, small, db))
	before, err := os.Stat(path)
	require.NoError(t, err)

	began, logs := startOver(t, small, db, path, false)

	assert.True(t, began)
	assert.Contains(t, logs, "compacted the database")
	after, err := os.Stat(path)
	require.NoError(t, err)
	assert.Less(t, after.Size(), before.Size()-(7<<20), "the file itself shrank")
	assert.False(t, worthCompacting(t, small, db), "the next start has nothing to do")
	assert.NoFileExists(t, filepath.Join(filepath.Dir(path), "backups", compactMarker))

	began, logs = startOver(t, small, db, path, false)
	assert.False(t, began)
	assert.Empty(t, logs, "an ordinary start says nothing about it")
}

// Each start that leaves the file alone though a quarter of it is free says why, and touches nothing.
func TestCompactAtStart_LeavesTheFileAlone(t *testing.T) {
	small := smallCompactionOf(1 << 20)
	tests := []struct {
		name       string
		c          func(compaction) compaction
		live, free int
		upgraded   bool
		tried      time.Duration
		why        string
	}{
		{"too little to give back", func(compaction) compaction { return startCompaction }, 1, 8, true, 0, ""},
		{"under a quarter of the file", func(c compaction) compaction { return c }, 16, 4, true, 0, ""},
		{"no room on the disk", func(c compaction) compaction { c.leave = 1 << 60; return c }, 1, 8, true, 0, "MB free and it takes"},
		{"too large for a start to wait for", func(c compaction) compaction { c.maxLive = 1; return c }, 1, 8, false, 0, "a start could outlast what waits for it"},
		{"a disk too slow for the time a start has", func(c compaction) compaction {
			c.speed = func(string) (float64, error) { return 1 << 10, nil }
			return c
		}, 1, 8, false, 0, "the disk writes 0 MB a second"},
		{"an earlier try did not finish", func(c compaction) compaction { return c }, 1, 8, false, time.Hour, "an earlier try did not finish"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, path := roomy(t, tt.live, tt.free)
			if tt.tried > 0 {
				tried(t, path, tt.tried)
			}

			began, logs := startOver(t, tt.c(small), db, path, tt.upgraded)

			assert.False(t, began)
			if tt.why == "" {
				assert.Empty(t, logs)
				return
			}
			assert.Contains(t, logs, tt.why)
			assert.Equal(t, 1, bytes.Count([]byte(logs), []byte("\n")), "one line")
			assert.NoDirExists(t, filepath.Join(filepath.Dir(path), compactScratch))
		})
	}
}

// An upgrade's own start is not held to the size or an earlier try, since the updater waits for as long as its
// rehearsal says; a week later an ordinary start tries again too.
func TestCompactAtStart_TriesAgain(t *testing.T) {
	small := smallCompactionOf(1 << 20)
	small.maxLive = 1
	db, path := roomy(t, 1, 8)
	tried(t, path, time.Hour)
	began, _ := startOver(t, small, db, path, true)
	assert.True(t, began, "at the next upgrade")

	db, path = roomy(t, 1, 8)
	tried(t, path, 8*24*time.Hour)
	began, _ = startOver(t, smallCompactionOf(1<<20), db, path, false)
	assert.True(t, began, "a week after the earlier try")
}

// Out of time, the rewrite is taken back whole, the log it filled is given back, and the next start leaves it alone.
func TestCompactAtStart_OutOfTime_LeavesTheDatabaseAsItWasAndDoesNotTryAtEveryStart(t *testing.T) {
	c := smallCompactionOf(1 << 20)
	c.within = time.Millisecond
	c.speed = func(string) (float64, error) { return 1 << 50, nil }
	db, path := roomy(t, 32, 32)

	began, logs := startOver(t, c, db, path, false)

	require.True(t, began)
	assert.Contains(t, logs, "the database was not compacted; the next try is in a week")
	var kept int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM kept`).Scan(&kept))
	assert.Equal(t, 32, kept)
	log, err := os.Stat(path + "-wal")
	require.NoError(t, err)
	assert.Zero(t, log.Size())

	began, logs = startOver(t, smallCompactionOf(1<<20), db, path, false)
	assert.False(t, began)
	assert.Contains(t, logs, "an earlier try did not finish")
}

// Another program that holds the database open makes the rewrite fail, which the start survives.
func TestCompactAtStart_ADatabaseInUse_IsLoggedAndTheStartGoesOn(t *testing.T) {
	db, path := roomy(t, 1, 8)
	giveUpSoon(t, db)
	other, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	tx, err := other.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	_, err = tx.Exec(`DELETE FROM kept`)
	require.NoError(t, err)

	_, logs := startOver(t, smallCompactionOf(1<<20), db, path, false)

	assert.Contains(t, logs, "the database was not compacted")
	require.NoError(t, tx.Rollback())
	assert.NoError(t, db.PingContext(t.Context()))
}

// A disk found too slow is not timed again by every start.
func TestCompactAtStart_ADiskTooSlow_IsLeftAloneForAWeek(t *testing.T) {
	timed := 0
	c := smallCompactionOf(1 << 20)
	c.speed = func(string) (float64, error) { timed++; return 1 << 10, nil }
	db, path := roomy(t, 1, 8)
	for range 3 {
		startOver(t, c, db, path, false)
	}
	assert.Equal(t, 1, timed)

	began, _ := startOver(t, c, db, path, true)
	assert.True(t, began, "an upgrade waits for as long as it takes")
	assert.Equal(t, 1, timed)
}

func TestWriteSpeed_TimesTheFolderAndLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	speed, err := writeSpeed(dir)
	require.NoError(t, err)
	assert.Positive(t, speed)
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, left)
	_, err = writeSpeed(filepath.Join(dir, "gone"))
	assert.Error(t, err)
}

// Killed once its rewrite was in the log, a start leaves the mark and maybe its scratch folder. The next has nothing to
// compact and takes both away, so a purge soon after is not left alone for a week.
func TestCompactAtStart_AfterAKillBehindTheRewrite_ClearsWhatItLeft(t *testing.T) {
	db, path := roomy(t, 8, 1)
	tried(t, path, time.Hour)
	scratch := filepath.Join(filepath.Dir(path), compactScratch)
	require.NoError(t, os.Mkdir(scratch, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(scratch, "etilqs_0"), nil, 0o600))

	_, logs := startOver(t, smallCompactionOf(1<<20), db, path, false)

	assert.Empty(t, logs)
	assert.NoFileExists(t, filepath.Join(filepath.Dir(path), "backups", compactMarker))
	assert.NoDirExists(t, scratch)
}

// A reader keeps the pages it began on, so the file can't shrink yet: the log says so rather than that it was compacted.
func TestCompactAtStart_WhileSomethingReads_SaysTheFileIsStillFullSize(t *testing.T) {
	db, path := roomy(t, 1, 8)
	giveUpSoon(t, db)
	other, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	tx, err := other.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	var n int
	require.NoError(t, tx.QueryRow(`SELECT COUNT(*) FROM kept`).Scan(&n))

	_, logs := startOver(t, smallCompactionOf(1<<20), db, path, false)

	assert.Contains(t, logs, "keeps the file at its full size")
	assert.NotContains(t, logs, "compacted the database")
	require.NoError(t, tx.Rollback())
}

func smallCompactionOf(minFree int64) compaction {
	c := startCompaction
	c.minFree = minFree
	return c
}

func tried(t *testing.T, dbPath string, ago time.Duration) {
	t.Helper()
	marker := filepath.Join(filepath.Dir(dbPath), "backups", compactMarker)
	require.NoError(t, leaveMarker(marker))
	require.NoError(t, os.Chtimes(marker, time.Now().Add(-ago), time.Now().Add(-ago)))
}
