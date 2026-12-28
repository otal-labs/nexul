package storage

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"

	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
)

func TestMigrate_ClosedDB_Error(t *testing.T) {
	db, err := OpenDB(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	require.NoError(t, db.Close())

	err = Migrate(db)
	require.Error(t, err)
}

func TestApplyMigration_InvalidSQL_Error(t *testing.T) {
	db := newTestDB(t)
	err := applyMigration(db, "bad", "THIS IS NOT SQL;")
	require.Error(t, err)
}

func freshDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	testutil.Unsynced(path)
	db, err := OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func TestPending_FreshDB_ListsEveryEmbeddedVersion(t *testing.T) {
	db := freshDB(t)

	pending, err := Pending(db)
	require.NoError(t, err)

	want, err := embeddedVersions()
	require.NoError(t, err)
	assert.Equal(t, want, pending)
}

func TestPending_FullyMigratedDB_IsEmpty(t *testing.T) {
	db := newTestDB(t)

	pending, err := Pending(db)
	require.NoError(t, err)
	assert.Empty(t, pending)
}

func TestMigrate_Twice_AppliesPrivateInvitationMigrationOnceAndPreservesActiveStatus(t *testing.T) {
	db := newTestDB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-1', 'alice', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))

	var applied int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM schema_migrations WHERE version = '0002_private_invitations'`).Scan(&applied))
	assert.Equal(t, 1, applied, "schema_migrations is the idempotence guard for the SQLite ADD COLUMN in 0002")
	files, err := fs.Glob(migrationFS, "migrations/*.sql")
	require.NoError(t, err)
	var recorded int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&recorded))
	assert.Equal(t, len(files), recorded, "each embedded migration recorded exactly once")
	var status string
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT account_status FROM users WHERE id = 'u-1'`).Scan(&status))
	assert.Equal(t, "active", status)
}

func TestMigrateWithBackup_WritesABackupOnlyWhenMigrationsArePending(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-1])
	dir := filepath.Join(t.TempDir(), "backups")

	applied, err := MigrateWithBackup(db, dir, "v0.2.0", nil)
	require.NoError(t, err)
	assert.Positive(t, applied)
	names, err := databaseNames(dir, backupPrefix)
	require.NoError(t, err)
	require.Len(t, names, 1, "a migration is pending, so a backup is written")
	// Gone before the second run: a name holds only the second, so one written again at once would look like the first.
	require.NoError(t, os.Remove(filepath.Join(dir, names[0])))

	applied, err = MigrateWithBackup(db, dir, "v0.2.0", nil)
	require.NoError(t, err)
	assert.Zero(t, applied)
	names, err = databaseNames(dir, backupPrefix)
	require.NoError(t, err)
	assert.Empty(t, names, "nothing pending on the second run, so no new backup")
}

// The page a starting server shows counts these, so it must hear the start and every migration, in order.
func TestMigrateWithBackup_ReportsEachMigrationApplied(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-3])
	var heard [][2]int

	applied, err := MigrateWithBackup(db, t.TempDir(), "v0.2.0", func(done, total int, _ string) { heard = append(heard, [2]int{done, total}) })

	require.NoError(t, err)
	assert.Equal(t, [][2]int{{0, 3}, {1, 3}, {2, 3}, {3, 3}}, heard)
	assert.Equal(t, 3, applied)
}

func TestMigrateWithBackup_FailedMigration_NamesTheSnapshotItTook(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Exec(`DELETE FROM schema_migrations WHERE version = '0001_schema'`)
	require.NoError(t, err)
	dir := t.TempDir()

	_, err = MigrateWithBackup(db, dir, "v0.2.0", nil)

	require.ErrorContains(t, err, "apply migration 0001_schema")
	names, nerr := databaseNames(dir, backupPrefix)
	require.NoError(t, nerr)
	require.Len(t, names, 1)
	assert.Contains(t, err.Error(), filepath.Join(dir, names[0]))
}

// A start killed part-way through an upgrade leaves the database between two releases. The start that finishes it
// must keep the one snapshot the older release can still open, not put a half-upgraded copy in front of it.
func TestMigrateWithBackup_FinishingAnInterruptedUpgrade_KeepsTheSnapshotFromBeforeIt(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-4])
	before := appliedMigrations(t, db)
	dir := t.TempDir()
	_, err = snapshotBeforeUpgrade(db, dir, "v9.9.9")
	require.NoError(t, err)
	migrateUpTo(t, db, versions[len(versions)-2])
	unfinished := filepath.Join(dir, "nexul-v9.9.8-20260101T000000.db.tmp")
	require.NoError(t, os.WriteFile(unfinished, []byte("a snapshot an earlier kill cut short"), 0o600))

	_, err = MigrateWithBackup(db, dir, "v9.9.9", nil)
	require.NoError(t, err)

	pending, err := Pending(db)
	require.NoError(t, err)
	assert.Empty(t, pending, "the upgrade is finished")
	names, err := databaseNames(dir, backupPrefix)
	require.NoError(t, err)
	require.Len(t, names, 1, "no second snapshot")
	assert.Equal(t, before, snapshotMigrations(t, newestBackupPath(dir)), "the newest snapshot is the database from before the upgrade")
	assert.NoFileExists(t, filepath.Join(dir, upgradeMarker), "a finished upgrade leaves no marker for the next one to trust")
	assert.NoFileExists(t, unfinished, "nothing else ever removes a half-written snapshot, and it is as large as the database")
}

// The owner restored that snapshot and ran the older release again: the next upgrade starts from new data, so it
// needs a snapshot of its own, whatever an earlier attempt left behind.
func TestMigrateWithBackup_UpgradingAgainAfterARestore_TakesANewSnapshot(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-2])
	dir := t.TempDir()
	_, err = snapshotBeforeUpgrade(db, dir, "v9.9.9")
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-after-restore', 'alice', 1, 1)`)
	require.NoError(t, err)

	_, err = MigrateWithBackup(db, dir, "v9.9.9", nil)
	require.NoError(t, err)

	snapshot, err := OpenDB(newestBackupPath(dir))
	require.NoError(t, err)
	defer func() { require.NoError(t, snapshot.Close()) }()
	var kept int
	require.NoError(t, snapshot.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM users WHERE id = 'u-after-restore'`).Scan(&kept))
	assert.Equal(t, 1, kept, "the newest snapshot holds what was written since the restore")
}

func appliedMigrations(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&n))
	return n
}

func snapshotMigrations(t *testing.T, path string) int {
	t.Helper()
	db, err := OpenDB(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	return appliedMigrations(t, db)
}

func TestBackup_FileOpensWithTheSameTables(t *testing.T) {
	db := newTestDB(t)
	dir := t.TempDir()

	path, err := Backup(db, dir, "v0.2.0")
	require.NoError(t, err)
	assert.FileExists(t, path)
	assert.NoFileExists(t, path+".tmp")

	backupDB, err := OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, backupDB.Close()) })

	var originalTables, backupTables []string
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	require.NoError(t, err)
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		originalTables = append(originalTables, name)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())

	rows, err = backupDB.Query(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	require.NoError(t, err)
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		backupTables = append(backupTables, name)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())

	assert.NotEmpty(t, originalTables)
	assert.Equal(t, originalTables, backupTables)
}

func TestPruneBackups_KeepsTheNewestFive(t *testing.T) {
	dir := t.TempDir()
	for i := range 8 {
		name := filepath.Join(dir, "nexul-v0.2.0-2026091"+string(rune('0'+i))+"T000000.db")
		require.NoError(t, os.WriteFile(name, []byte("x"), 0o600))
	}

	require.NoError(t, PruneBackups(dir, 5, ""))

	names, err := databaseNames(dir, backupPrefix)
	require.NoError(t, err)
	require.Len(t, names, 5)
	assert.Equal(t, "nexul-v0.2.0-20260917T000000.db", names[len(names)-1], "newest name survives")
}

// "v0.3.110" sorts before "v0.3.99" as text, so ordered by whole name the snapshot just taken was the first one
// pruned and the downgrade guard named an old one as newest.
func TestPruneBackups_AcrossReleases_KeepsTheNewestByTheTimeInTheName(t *testing.T) {
	dir := t.TempDir()
	older := []string{
		"nexul-v0.3.95-20260301T020000.db", "nexul-v0.3.96-20260302T020000.db", "nexul-v0.3.97-20260303T020000.db",
		"nexul-v0.3.98-20260304T020000.db", "nexul-v0.3.99-20260305T020000.db",
	}
	const newest = "nexul-v0.3.110-20260306T020000.db"
	for _, name := range append(older, newest) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("snapshot"), 0o600))
	}

	assert.Equal(t, filepath.Join(dir, newest), newestBackupPath(dir))
	require.NoError(t, PruneBackups(dir, 5, ""))

	names, err := databaseNames(dir, backupPrefix)
	require.NoError(t, err)
	assert.Equal(t, append(older[1:], newest), names, "the oldest by time goes, whatever its version sorts as")
}

// A server with nothing to migrate only reads the backups folder, which may be on a disk that is read-only by now.
func TestMigrateWithBackup_NothingPendingAndTheMarkerCannotBeRemoved_StillStarts(t *testing.T) {
	db := newTestDB(t)
	dir := filepath.Join(t.TempDir(), "backups")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, upgradeMarker), []byte("nexul-v1.db\n1\n"), 0o600))
	require.NoError(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o755)) })

	applied, err := MigrateWithBackup(db, dir, "v2", nil)

	require.NoError(t, err)
	assert.Zero(t, applied)
}

func TestFreeName_TakenThisSecond_IsNotHandedOutAgain(t *testing.T) {
	dir := t.TempDir()
	first := freeName(dir, failedUpgradePrefix)
	require.NoError(t, os.WriteFile(filepath.Join(dir, first), nil, 0o600))
	assert.NotEqual(t, first, freeName(dir, failedUpgradePrefix))
}

// A clock set back leaves every earlier snapshot looking newer than the one just taken.
func TestMigrateWithBackup_AClockSetBack_KeepsTheSnapshotItTook(t *testing.T) {
	versions, err := embeddedVersions()
	require.NoError(t, err)
	db := migrateBefore(t, versions[len(versions)-1])
	dir := t.TempDir()
	for i := range 5 {
		ahead := time.Now().UTC().AddDate(0, 0, i+1).Format("20060102T150405")
		require.NoError(t, os.WriteFile(filepath.Join(dir, backupPrefix+"v1-"+ahead+".db"), nil, 0o600))
	}

	_, err = MigrateWithBackup(db, dir, "v2", nil)

	require.NoError(t, err)
	own, err := filepath.Glob(filepath.Join(dir, backupPrefix+"v2-*.db"))
	require.NoError(t, err)
	assert.Len(t, own, 1, "the snapshot to go back to outlives the prune that follows it")
	names, err := databaseNames(dir, backupPrefix)
	require.NoError(t, err)
	assert.Len(t, names, 5)
}

func TestPruneBackups_MissingDir_NoError(t *testing.T) {
	require.NoError(t, PruneBackups(filepath.Join(t.TempDir(), "missing"), 5, ""))
}

func TestMigrateWithBackup_DowngradeGuard_FiresOnAnUnknownSchemaVersion(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, "9999_from_the_future", time.Now().Unix())
	require.NoError(t, err)
	dir := t.TempDir()

	_, err = MigrateWithBackup(db, dir, "v0.1.0", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "9999_from_the_future")
	assert.Contains(t, err.Error(), "is newer than this binary (v0.1.0)")
	assert.Contains(t, err.Error(), "restore the newest snapshot in "+dir)
}

func TestMigrateWithBackup_DowngradeGuard_NamesTheNewestBackupFile(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, "9999_from_the_future", time.Now().Unix())
	require.NoError(t, err)
	dir := t.TempDir()
	older := filepath.Join(dir, "nexul-v0.1.0-20260101T000000.db")
	newest := filepath.Join(dir, "nexul-v0.1.0-20260201T000000.db")
	require.NoError(t, os.WriteFile(older, []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(newest, []byte("x"), 0o600))

	_, err = MigrateWithBackup(db, dir, "v0.1.0", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), newest)
}

func TestMigrateWithBackup_ClosedDB_Error(t *testing.T) {
	db := freshDB(t)
	require.NoError(t, db.Close())

	_, err := MigrateWithBackup(db, t.TempDir(), "v0.2.0", nil)
	require.Error(t, err)
}

// The check reads every reference in the database, from the disk each time when memory can't hold them, so an upgrade of
// many migrations takes it twice and not once each.
func TestApplyPending_ChecksTheReferencesTwiceHoweverManyMigrations(t *testing.T) {
	t.Parallel()
	for pending, want := range map[int]int{1: 1, 2: 2, 12: 2} {
		path, versions := pendingLast(t, pending)
		counted, st := countedOver(t, path)
		require.NoError(t, applyPending(counted, versions, referencesCheck, func(int, int, string) {}))
		checks := 0
		for _, text := range st.Texts() {
			if strings.Contains(text, "foreign_key_check") {
				checks++
			}
		}
		assert.Equal(t, want, checks, "%d migrations", pending)
	}
}

func TestApplyPending_AReferenceBrokenOnTheWay_IsRefusedByTheLastAndByEveryStartAfter(t *testing.T) {
	t.Parallel()
	path, versions := pendingLast(t, 5)
	db, err := OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	breakOne := func(done, _ int, _ string) {
		if done == 2 {
			orphan(t, db)
		}
	}
	require.ErrorContains(t, applyPending(db, versions, referencesCheck, breakOne), "a row in ticket_labels references a missing tickets")

	left, err := Pending(db)
	require.NoError(t, err)
	assert.Equal(t, versions[4:], left, "the last one is not recorded, so no server serves this database")
	script, err := migrationFS.ReadFile("migrations/" + left[0] + ".sql")
	require.NoError(t, err)
	killed := errors.New("killed before the check")
	require.ErrorIs(t, applyScript(db, left[0], string(script), func(*sql.Tx) error { return killed }), killed)
	require.ErrorContains(t, applyPending(db, left, referencesCheck, func(int, int, string) {}), "references a missing tickets", "nor does a start after one killed there")
}

// A start that nothing rehearsed, such as a new container image's: the way back is the snapshot from before its first
// migration, also once a second start has tried.
func TestMigrateWithBackup_AReferenceBrokenOnTheWay_NamesTheSnapshotFromBeforeEveryTime(t *testing.T) {
	t.Parallel()
	path, versions := pendingLast(t, 5)
	db, err := OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	breaksAfter(t, db, versions[1])
	dir := filepath.Join(t.TempDir(), "backups")
	for range 2 {
		_, err = MigrateWithBackup(db, dir, "v9.9.9", nil)
		require.ErrorContains(t, err, "references a missing tickets")
		snapshots, serr := snapshotNames(dir)
		require.NoError(t, serr)
		require.Len(t, snapshots, 1)
		assert.ErrorContains(t, err, snapshots[0])
		before, serr := OpenDB(filepath.Join(dir, snapshots[0]))
		require.NoError(t, serr)
		pending, serr := Pending(before)
		require.NoError(t, serr)
		require.NoError(t, before.Close())
		assert.Equal(t, versions, pending)
	}
}

func TestMigrateWithBackup_NothingPending_ChecksNoReference(t *testing.T) {
	t.Parallel()
	path, versions := pendingLast(t, 1)
	db, st := countedOver(t, path)
	require.NoError(t, applyPending(db, versions, referencesCheck, func(int, int, string) {}))
	st.Reset()
	applied, err := MigrateWithBackup(db, t.TempDir(), "v9.9.9", nil)
	require.NoError(t, err)
	assert.Zero(t, applied)
	assert.NotContains(t, strings.Join(st.Texts(), "\n"), "foreign_key_check")
}

func TestApplyPending_AReferenceBrokenBefore_LeavesTheDatabaseToTheReleaseItCameFrom(t *testing.T) {
	t.Parallel()
	path, versions := pendingLast(t, 5)
	db, err := OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	orphan(t, db)
	require.ErrorContains(t, applyPending(db, versions, referencesCheck, func(int, int, string) {}), "references a missing tickets")
	left, err := Pending(db)
	require.NoError(t, err)
	assert.Equal(t, versions, left, "no migration was applied")
}

// orphan writes a label of a ticket that isn't there, as a migration could, which runs without enforcement.
func orphan(t *testing.T, db *sql.DB) {
	t.Helper()
	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	for _, stmt := range []string{`PRAGMA foreign_keys = OFF`, `INSERT INTO ticket_labels (ticket_id, label) VALUES ('t-gone', 'x')`, `PRAGMA foreign_keys = ON`} {
		_, err := conn.ExecContext(t.Context(), stmt)
		require.NoError(t, err)
	}
	require.NoError(t, conn.Close())
}

// breaksAfter has the database break a reference as version is recorded, so the next migration's check would be the first to
// see it. A copy of the database does the same.
func breaksAfter(t *testing.T, db *sql.DB, version string) {
	t.Helper()
	_, err := db.Exec(`CREATE TRIGGER breaks AFTER INSERT ON schema_migrations WHEN NEW.version = '` + version + `' BEGIN
INSERT INTO ticket_labels (ticket_id, label) VALUES ('t-gone', 'x'); END`)
	require.NoError(t, err)
}

// pendingLast is a database file with only the last n migrations still to apply, and their versions.
func pendingLast(t *testing.T, n int) (path string, versions []string) {
	t.Helper()
	all, err := embeddedVersions()
	require.NoError(t, err)
	versions = all[len(all)-n:]
	path, err = databasePath(migrateBefore(t, versions[0]))
	require.NoError(t, err)
	return path, versions
}

func countedOver(t *testing.T, path string) (*sql.DB, *testutil.Statements) {
	t.Helper()
	inner, err := sqlite.NewConnector(path + "?" + pragmas)
	require.NoError(t, err)
	db, st := testutil.OpenCounted(inner)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db, st
}
