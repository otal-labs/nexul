package storage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRehearse_MigratesACopyAndLeavesTheDatabaseAsItWas(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-3])
	path := dbFile(t, db)
	before := appliedMigrations(t, db)
	leftover := filepath.Join(filepath.Dir(path), "backups", rehearsalPrefix+"20260101T000000.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(leftover), 0o700))
	require.NoError(t, os.WriteFile(leftover, []byte("a rehearsal a kill cut short"), 0o600))

	r, err := Rehearse(t.Context(), path, "v9.9.9")

	require.NoError(t, err)
	assert.Equal(t, len(versions)-before, r.Applied)
	assert.Equal(t, before, appliedMigrations(t, db), "the database itself is only read")
	left, err := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "*"))
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(filepath.Dir(path), "backups", rehearsalNote)}, left, "neither this copy nor an earlier one stays on the database's disk")
}

func TestRehearse_FailingMigration_NamesItAndChangesNothing(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Exec(`DELETE FROM schema_migrations WHERE version = '0001_schema'`)
	require.NoError(t, err)
	path := dbFile(t, db)

	_, err = Rehearse(t.Context(), path, "v9.9.9")

	require.ErrorContains(t, err, "apply migration 0001_schema")
	pending, perr := Pending(db)
	require.NoError(t, perr)
	assert.Equal(t, []string{"0001_schema"}, pending, "the failure was the copy's")
	left, gerr := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", rehearsalPrefix+"*"))
	require.NoError(t, gerr)
	assert.Empty(t, left)
}

// The rehearsal is the only check after each migration an upgrade gets, so it finds what the end no longer shows, names the
// migration at fault, and never leaves a start believing it passed.
func TestRehearse_AMigrationThatBreaksReferences_IsNamed(t *testing.T) {
	for name, tc := range map[string]struct{ stmt, later string }{
		"a broken row": {orphanSQL, `SELECT 1`},
		"a broken row a later migration takes away": {orphanSQL, `DELETE FROM ticket_labels WHERE ticket_id = 't-gone'`},
		"a parent whose key is gone": {`CREATE TABLE acme_parent (id TEXT); CREATE TABLE acme_child (parent TEXT REFERENCES acme_parent(id));
			INSERT INTO acme_child VALUES ('a')`, `SELECT 1`},
	} {
		t.Run(name, func(t *testing.T) {
			path, versions := pendingLast(t, 6)
			dir := filepath.Join(filepath.Dir(path), "backups")
			_, err := Rehearse(t.Context(), path, "v9.9.9")
			require.NoError(t, err)
			require.FileExists(t, filepath.Join(dir, rehearsalNote))
			stepOf(t, versions[1], tc.stmt)
			stepOf(t, versions[3], tc.later)

			_, err = Rehearse(t.Context(), path, "v9.9.9")

			require.ErrorContains(t, err, "migration "+versions[1])
			left, gerr := filepath.Glob(filepath.Join(dir, "*"))
			require.NoError(t, gerr)
			assert.Empty(t, left, "neither the copy nor the note of the rehearsal before")
			pending, perr := Pending(reopened(t, path))
			require.NoError(t, perr)
			assert.Equal(t, versions, pending, "the database itself was only read")
		})
	}
}

func TestRehearse_SchemaNewerThanTheBinary_Refused(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES ('9999_from_the_future', ?)`, time.Now().Unix())
	require.NoError(t, err)

	_, err = Rehearse(t.Context(), dbFile(t, db), "v0.1.0")

	require.ErrorContains(t, err, "is newer than this binary (v0.1.0)")
}

func TestRehearse_NoDatabase_Refused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nexul.db")

	_, err := Rehearse(t.Context(), path, "v9.9.9")

	require.ErrorContains(t, err, "no database at")
	assert.NoFileExists(t, path, "a rehearsal never creates the database it was pointed at")
}

// dbFile is the file db was opened on.
func dbFile(t *testing.T, db *sql.DB) string {
	t.Helper()
	var seq int
	var name, file string
	require.NoError(t, db.QueryRowContext(t.Context(), `PRAGMA database_list`).Scan(&seq, &name, &file))
	return file
}

// An upgrade whose migrations stopped part-way leaves a database no older release opens; the rollback puts the
// snapshot from before it back and keeps the half-migrated one beside it.
func TestRollBackUpgrade_CutShort_PutsTheSnapshotBack(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-4])
	path := dbFile(t, db)
	dir := filepath.Join(filepath.Dir(path), "backups")
	before := appliedMigrations(t, db)
	_, err = snapshotBeforeUpgrade(db, dir, "v9.9.9")
	require.NoError(t, err)
	migrateUpTo(t, db, versions[len(versions)-2])
	require.NoError(t, db.Close())

	keptAs, err := RollBackUpgrade(t.Context(), path, time.Time{})

	require.NoError(t, err)
	require.NotEmpty(t, keptAs)
	assert.Equal(t, before, snapshotMigrations(t, path), "the database is the one from before the upgrade")
	assert.Greater(t, snapshotMigrations(t, filepath.Join(dir, keptAs)), before, "the half-migrated one is kept to look into")
	assert.NoFileExists(t, filepath.Join(dir, upgradeMarker))
	again, err := RollBackUpgrade(t.Context(), path, time.Time{})
	require.NoError(t, err)
	assert.Empty(t, again, "a second rollback finds nothing to undo")
}

// A new server that failed before its first migration left the database as it was: nothing is swapped, even under a
// marker an earlier upgrade left.
func TestRollBackUpgrade_NothingMigrated_LeavesTheDatabase(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)/2])
	path := dbFile(t, db)
	dir := filepath.Join(filepath.Dir(path), "backups")
	_, err = snapshotBeforeUpgrade(db, dir, "v9.9.9")
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-kept', 'alice', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	keptAs, err := RollBackUpgrade(t.Context(), path, time.Time{})

	require.NoError(t, err)
	assert.Empty(t, keptAs)
	reopened, err := OpenDB(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, reopened.Close()) }()
	var n int
	require.NoError(t, reopened.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM users WHERE id = 'u-kept'`).Scan(&n))
	assert.Equal(t, 1, n, "a row written after the snapshot is still there")
}

// A new release that migrated and then failed before it served has cleared its marker; the snapshot its start took
// after the upgrade began is what goes back, and one from before that is never taken for it.
func TestRollBackUpgrade_MigratedThenFailed_PutsItsStartSnapshotBack(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-3])
	path := dbFile(t, db)
	dir := filepath.Join(filepath.Dir(path), "backups")
	before := appliedMigrations(t, db)
	began := time.Now().Add(-time.Second)
	_, err = MigrateWithBackup(db, dir, "v9.9.9", nil)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	require.NoFileExists(t, filepath.Join(dir, upgradeMarker))
	require.NoError(t, os.Chmod(path, 0o640))

	untouched, err := RollBackUpgrade(t.Context(), path, time.Now().Add(time.Minute))
	require.NoError(t, err)
	assert.Empty(t, untouched, "a snapshot from before the upgrade began is not its own")

	keptAs, err := RollBackUpgrade(t.Context(), path, began)

	require.NoError(t, err)
	require.NotEmpty(t, keptAs)
	assert.Equal(t, before, snapshotMigrations(t, path), "the database is the one from before the upgrade")
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm(), "it opens to whoever the one it replaced did")
	again, err := RollBackUpgrade(t.Context(), path, began)
	require.NoError(t, err)
	assert.Empty(t, again, "the snapshot now holds what the database holds, so there is nothing left to undo")
}

// An upgrade cut short after its migrations and made again to a later release leaves a snapshot for each. The release
// from before opens only the ones it wrote, and of those the newest holds what a restore in between put in service.
func TestRollBackUpgrade_SeveralSnapshotsSince_TakesTheNewestTheOldReleaseOpens(t *testing.T) {
	live := placeDB(t, "after both upgrades")
	dir := filepath.Join(filepath.Dir(live), "backups")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	behind := func(n int) string {
		return fmt.Sprintf(`DELETE FROM schema_migrations WHERE version IN (SELECT version FROM schema_migrations ORDER BY version DESC LIMIT %d)`, n)
	}
	began := time.Now()
	for i, snapshot := range []struct {
		mark, version string
		behind        int
	}{{"before the upgrade", "v2", 2}, {"restored in between", "v2", 2}, {"after the first upgrade", "v3", 1}} {
		taken := began.Add(time.Duration(i+1) * time.Minute)
		path := filepath.Join(dir, backupPrefix+snapshot.version+"-"+taken.UTC().Format("20060102T150405")+".db")
		require.NoError(t, copyFile(placeDB(t, snapshot.mark, behind(snapshot.behind)), path))
		require.NoError(t, os.Chtimes(path, taken, taken))
	}

	// Both are older databases someone put there since: a backup downloaded from the bucket, and a snapshot copied back.
	for _, name := range []string{"nexul-aaaaaaaa-v1-", "nexul-v1-"} {
		path := filepath.Join(dir, name+began.UTC().AddDate(0, -1, 0).Format("20060102T150405")+".db")
		require.NoError(t, copyFile(placeDB(t, "a month ago", behind(3)), path))
		require.NoError(t, os.Chtimes(path, began.Add(time.Hour), began.Add(time.Hour)))
	}
	downloaded := filepath.Join(dir, "nexul-aaaaaaaa-v2-"+began.UTC().Add(time.Minute).Format("20060102T150405")+".db")
	require.NoError(t, copyFile(placeDB(t, "downloaded, of today", behind(3)), downloaded))

	names, err := snapshotNames(dir)
	require.NoError(t, err)
	last := names[len(names)-1]
	require.NoError(t, os.WriteFile(filepath.Join(dir, upgradeMarker), fmt.Appendf(nil, "%s\n%d\n", last, snapshotMigrations(t, filepath.Join(dir, last))), 0o600))

	_, err = RollBackUpgrade(t.Context(), live, began)

	require.NoError(t, err)
	assert.Equal(t, "restored in between", markOf(t, live))
}

func TestRollBackUpgrade_StoppedMidSwap_FinishesIt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nexul.db")
	snapshot := newTestDB(t)
	require.NoError(t, os.Rename(dbFile(t, snapshot), path+".rollback"))

	_, err := RollBackUpgrade(t.Context(), path, time.Time{})

	require.NoError(t, err)
	assert.FileExists(t, path)
	assert.NoFileExists(t, path+".rollback")
}

// A log that could not be folded in is moved after its database; stopped between the two, the rollback must not leave
// it for SQLite to replay onto the snapshot.
func TestRollBackUpgrade_StoppedBeforeTheOldLogMoved_TakesItAlong(t *testing.T) {
	live := placeDB(t, "snapshot")
	dir := filepath.Join(filepath.Dir(live), "backups")
	require.NoError(t, os.Rename(live, live+rollbackSuffix))
	kept := "failed-upgrade-20260301T020000.db"
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, kept), nil, 0o600))
	require.NoError(t, os.WriteFile(live+"-wal", []byte("rows of the undone release"), 0o600))

	keptAs, err := RollBackUpgrade(t.Context(), live, time.Time{})

	require.NoError(t, err)
	assert.Equal(t, kept, keptAs)
	assert.NoFileExists(t, live+"-wal")
	assert.FileExists(t, filepath.Join(dir, kept+"-wal"))
	assert.Equal(t, "snapshot", markOf(t, live))
}

func TestRollBackUpgrade_NoDatabase_Refused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nexul.db")

	_, err := RollBackUpgrade(t.Context(), path, time.Time{})

	require.ErrorContains(t, err, "no database at")
	assert.NoFileExists(t, path)
}
