package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/dns"
)

func copyFile(src, dst string) error { return copyMode(src, dst, 0o600) }

// placeDB writes a migrated database that names itself in one row, closed, and returns its path.
func placeDB(t *testing.T, label string, alter ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "nexul.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	data, err := os.ReadFile(migratedTemplate(t))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	db, err := OpenDB(path)
	require.NoError(t, err)
	for _, stmt := range append([]string{`CREATE TABLE marks (v TEXT)`, `INSERT INTO marks VALUES ('` + label + `')`}, alter...) {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	return path
}

// prepareFrom prepares a restore of the backup at path.
func prepareFrom(ctx context.Context, dbPath, path string) (cp backups.Copy, err error) {
	src, err := OpenBackup(path)
	if err != nil {
		return cp, err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	return PrepareRestore(ctx, dbPath, src)
}

// unlocked stands for the start's hold in a test where nothing else touches the database.
func unlocked(dbPath string) *DatabaseLock { return &DatabaseLock{dbPath: dbPath} }

func markOf(t *testing.T, path string) string {
	t.Helper()
	db, err := OpenDB(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	var v string
	require.NoError(t, db.QueryRow(`SELECT v FROM marks`).Scan(&v))
	return v
}

// stageUnchecked puts the file at src where a start swaps it in, with a marker that vouches for its bytes: what a
// stage leaves, minus the checks, so the checks a start runs itself are what refuses it.
func stageUnchecked(t *testing.T, dbPath, src string) {
	t.Helper()
	scratch := RestoreDownloadPath(dbPath)
	require.NoError(t, os.MkdirAll(filepath.Dir(scratch), 0o700))
	require.NoError(t, copyFile(src, scratch))
	sum, err := sha256File(scratch)
	require.NoError(t, err)
	require.NoError(t, StageRestore(t.Context(), dbPath, scratch, backups.RestoreRequest{Name: "nexul-v1.0.0-20260301T020000.db", SHA256: sum, RequestedAt: time.Unix(1000, 0).UTC()}))
}

func markerOf(t *testing.T, dbPath string) restoreMarker {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(restoreDir(dbPath), pendingMarker))
	require.NoError(t, err)
	var m restoreMarker
	require.NoError(t, json.Unmarshal(body, &m))
	return m
}

func leftIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestApplyPendingRestore_ACopyThatMustNotGoLive_IsDroppedAndTheLiveDatabaseKept(t *testing.T) {
	t.Parallel()
	garbage := filepath.Join(t.TempDir(), "garbage.db")
	require.NoError(t, os.WriteFile(garbage, []byte("this was a database before the disk lost it"), 0o600))
	tests := []struct {
		name    string
		stage   func(t *testing.T, live string)
		wantMsg string
	}{
		{name: "changed after it was checked", stage: func(t *testing.T, live string) {
			stageUnchecked(t, live, placeDB(t, "staged"))
			require.NoError(t, copyFile(placeDB(t, "swapped in behind the marker"), filepath.Join(restoreDir(live), pendingCopy)))
		}, wantMsg: "changed after it was checked"},
		{name: "of a schema this server does not know", stage: func(t *testing.T, live string) {
			stageUnchecked(t, live, placeDB(t, "from the future", `INSERT INTO schema_migrations VALUES ('9999_from_the_future', 0)`))
		}, wantMsg: "newer than this server"},
		{name: "no longer a database", stage: func(t *testing.T, live string) { stageUnchecked(t, live, garbage) }, wantMsg: "not a readable SQLite database"},
		{name: "staged more than an hour before this start", stage: func(t *testing.T, live string) {
			stageUnchecked(t, live, placeDB(t, "staged yesterday"))
			m := markerOf(t, live)
			m.StagedAt = time.Now().Add(-RestoreLifetime - time.Minute)
			require.NoError(t, writeMarker(filepath.Join(restoreDir(live), pendingMarker), m))
		}, wantMsg: "waited more than an hour"},
		{name: "dated a month ahead of this start's clock", stage: func(t *testing.T, live string) {
			stageUnchecked(t, live, placeDB(t, "staged under a clock that ran ahead"))
			m := markerOf(t, live)
			m.StagedAt = time.Now().Add(30 * 24 * time.Hour)
			require.NoError(t, writeMarker(filepath.Join(restoreDir(live), pendingMarker), m))
		}, wantMsg: "waited more than an hour"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			live := placeDB(t, "live")
			backupDir := filepath.Join(filepath.Dir(live), "backups")
			tt.stage(t, live)

			out, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)

			require.NoError(t, err, "a refused copy must not stop the server starting on its own database")
			require.NotNil(t, out)
			assert.Contains(t, out.Error, tt.wantMsg)
			assert.Empty(t, out.KeptAs)
			assert.Equal(t, "live", markOf(t, live))
			assert.Empty(t, leftIn(t, restoreDir(live)), "the refused copy and its marker are gone, so the next start is clean")
			assert.Empty(t, leftIn(t, backupDir), "nothing was set aside")
		})
	}
}

// A server stopped between the swap and the marker's removal starts on the restored database; one whose copy and
// database are both gone refuses to start, since opening the path would make an empty instance.
func TestApplyPendingRestore_AfterAStopMidSwap_NeverStartsOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	marker := func(t *testing.T, dbPath string) string {
		t.Helper()
		body, err := json.Marshal(backups.RestoreRequest{Name: "nexul-v1.0.0-20260301T020000.db"})
		require.NoError(t, err)
		path := filepath.Join(restoreDir(dbPath), pendingMarker)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, body, 0o600))
		return path
	}

	t.Run("the copy is already live", func(t *testing.T) {
		t.Parallel()
		live := placeDB(t, "restored",
			`INSERT INTO backup_settings (id, instance_id, updated_at) VALUES (1, 'aaaaaaaa', 0)`,
			`INSERT INTO backup_proposal (id, proposal_id, changes, proposed_by, proposed_at) VALUES (1, 'p-1', '{"keep":1}', 'u-alice', 0)`,
			`INSERT INTO backups (id, name, status, origin, started_at) VALUES ('b1', 'nexul-aaaaaaaa-v1.0.0-20260301T020000.db', 'completed', 'schedule', 0)`)
		m := marker(t, live)

		out, err := ApplyPendingRestore(t.Context(), unlocked(live), filepath.Join(filepath.Dir(live), "backups"))

		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Empty(t, out.Error)
		assert.Equal(t, "restored", markOf(t, live))
		assert.NoFileExists(t, m)
		// The stop came before the restored database was made a writer of its own, so this start does it.
		db, err := OpenDB(live)
		require.NoError(t, err)
		defer func() { require.NoError(t, db.Close()) }()
		var id, origin string
		require.NoError(t, db.QueryRow(`SELECT instance_id FROM backup_settings`).Scan(&id))
		var waiting int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM backup_proposal`).Scan(&waiting))
		assert.Zero(t, waiting, "a change proposed before the backup was taken waits for nobody after it is restored")
		require.NoError(t, db.QueryRow(`SELECT origin FROM backups`).Scan(&origin))
		assert.NotEqual(t, "aaaaaaaa", id)
		assert.Len(t, id, 8)
		assert.Equal(t, "found", origin)
	})

	t.Run("the copy and the database are both gone", func(t *testing.T) {
		t.Parallel()
		gone := filepath.Join(t.TempDir(), "data", "nexul.db")
		m := marker(t, gone)

		_, err := ApplyPendingRestore(t.Context(), unlocked(gone), filepath.Join(filepath.Dir(gone), "backups"))

		require.ErrorContains(t, err, "both missing")
		assert.FileExists(t, m, "the marker stays, so the next start refuses too")
	})
}

func TestPrepareRestore_AFileThatCannotBeRestored_IsRefusedAndLeavesNothingStaged(t *testing.T) {
	t.Parallel()
	text := filepath.Join(t.TempDir(), "notes.txt")
	require.NoError(t, os.WriteFile(text, []byte("not a database"), 0o600))
	other := filepath.Join(t.TempDir(), "other.db")
	db, err := OpenDB(other)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE things (id INTEGER)`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	tests := []struct {
		name    string
		src     string
		wantMsg string
	}{
		{name: "not SQLite", src: text, wantMsg: "not a readable SQLite database"},
		{name: "another application's database", src: other, wantMsg: "not a Nexul database"},
		{name: "a newer server's backup", src: placeDB(t, "future", `INSERT INTO schema_migrations VALUES ('9999_from_the_future', 0)`), wantMsg: "upgrade the server before restoring it"},
		{name: "a missing file", src: filepath.Join(t.TempDir(), "absent.db"), wantMsg: "no such file"},
		{name: "a copy that breaks off part way", src: t.TempDir(), wantMsg: "is a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			live := placeDB(t, "live")

			_, err := prepareFrom(t.Context(), live, tt.src)

			require.ErrorContains(t, err, tt.wantMsg)
			assert.Empty(t, leftIn(t, restoreDir(live)))
		})
	}
}

func TestBackupsRepo_SecretAccessKey_IsSealedAtRest_ReadsAsNoneUnderAnotherKey_AndIsForgottenWithTheSettings(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	want := backups.Settings{
		Enabled: true, Endpoint: "https://s3.example.com", Bucket: "acme-backups", AccessKeyID: "AKIAEXAMPLE", SecretAccessKey: "s3cret-key",
		Keep: 14, UpdatedBy: "u-owner", UpdatedAt: time.Unix(1000, 0).UTC(),
	}
	require.NoError(t, s.Backups.SetSettings(ctx, want))
	require.NoError(t, s.Backups.Insert(ctx, backups.Backup{ID: "b1", Name: "nexul-v1.0.0-20260301T020000.db", Status: backups.StatusCompleted, Origin: backups.OriginSchedule, StartedAt: time.Unix(900, 0).UTC()}))

	got, err := s.Backups.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	var stored string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT secret_access_key FROM backup_settings`).Scan(&stored))
	assert.NotContains(t, stored, "s3cret-key", "the secret key is sealed at rest")

	// After a restore onto a machine with another auth secret, the card must still open so the key can be typed again.
	moved, err := New(s.db, []byte("fedcba9876543210fedcba9876543210")).Backups.Settings(ctx)
	require.NoError(t, err)
	assert.Empty(t, moved.SecretAccessKey)
	assert.False(t, moved.Enabled, "nothing is sent with a key that cannot be read")
	assert.Equal(t, want.Bucket, moved.Bucket)

	require.NoError(t, s.Backups.Forget(ctx))
	got, err = s.Backups.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, backups.Settings{}, got)
	rows, err := s.Backups.All(ctx)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

// The command is run from a shell, so the database and the file reach the checks as relative paths.
func TestPrepareRestore_RelativePaths_AreCheckedLikeAbsoluteOnes(t *testing.T) {
	src := placeDB(t, "from a shell")
	dir := t.TempDir()
	require.NoError(t, copyFile(src, filepath.Join(dir, "backup.db")))
	t.Chdir(dir)

	cp, err := prepareFrom(t.Context(), filepath.Join("data", "nexul.db"), "backup.db")

	require.NoError(t, err)
	assert.NotEmpty(t, cp.SchemaVersion)
}

// The database a restore replaces must outlive the start that replaced it. That start also migrates the restored
// copy, which snapshots it and prunes the snapshots to five by name, and "v0.3.110" sorts before "v0.3.99": under a
// snapshot's name the replaced database was the first file that prune deleted.
func TestApplyPendingRestore_TheReplacedDatabase_SurvivesTheMigrationPruneOfTheSameStart(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	backupDir := filepath.Join(filepath.Dir(live), "backups")
	require.NoError(t, os.MkdirAll(backupDir, 0o755))
	for _, v := range []string{"95", "96", "97", "98", "99"} {
		require.NoError(t, os.WriteFile(filepath.Join(backupDir, "nexul-v0.3."+v+"-20260301T020000.db"), []byte("snapshot"), 0o600))
	}
	// A migration that can run twice, so the newest one adding a column never breaks this test.
	behind := placeDB(t, "one migration behind", `DELETE FROM schema_migrations WHERE version = '0202_instance_backups'`)
	stageUnchecked(t, live, behind)

	out, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)
	require.NoError(t, err)
	require.Empty(t, out.Error)
	db, err := OpenDB(live)
	require.NoError(t, err)
	_, err = MigrateWithBackup(db, backupDir, "v0.3.110-beta", nil)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	require.NotEmpty(t, out.KeptAs)
	assert.Equal(t, "live", markOf(t, filepath.Join(backupDir, out.KeptAs)), "the replaced database is still there, and whole")
	names, err := databaseNames(backupDir, backupPrefix)
	require.NoError(t, err)
	assert.NotContains(t, names, out.KeptAs, "neither the prune nor the downgrade guard counts it as a snapshot")
}

// An upgrade killed mid-migration leaves a marker. Restoring a backup before the next start must not have that start
// take the killed upgrade's snapshot for its own, which is the one a failed upgrade would then be rolled back to.
func TestApplyPendingRestore_AnInterruptedUpgradesMarker_IsNotTheRestoredDatabasesSnapshot(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	backupDir := filepath.Join(filepath.Dir(live), "backups")
	require.NoError(t, os.MkdirAll(backupDir, 0o755))
	require.NoError(t, copyFile(placeDB(t, "snapshot of a killed upgrade"), filepath.Join(backupDir, "nexul-v0.3.1-20260301T020000.db")))
	require.NoError(t, os.WriteFile(filepath.Join(backupDir, upgradeMarker), []byte("nexul-v0.3.1-20260301T020000.db\n1\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(backupDir, rehearsalNote), nil, 0o600))
	stageUnchecked(t, live, placeDB(t, "restored", `DELETE FROM schema_migrations WHERE version = '0202_instance_backups'`))

	_, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)
	require.NoError(t, err)
	assert.NoFileExists(t, filepath.Join(backupDir, rehearsalNote), "the restored database was not the one rehearsed")
	db, err := OpenDB(live)
	require.NoError(t, err)
	_, err = MigrateWithBackup(db, backupDir, "v0.3.2", nil)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	taken, err := filepath.Glob(filepath.Join(backupDir, "nexul-v0.3.2-*.db"))
	require.NoError(t, err)
	require.Len(t, taken, 1, "the start snapshots the restored database")
	assert.Equal(t, "restored", markOf(t, taken[0]))
}

// A start stopped between setting the database aside and its write-ahead log following it leaves that log beside the
// path the restored copy lands on, where SQLite would replay the old database's pages onto the new one.
func TestApplyPendingRestore_ResumedAfterAStopBetweenTheRenames_LeavesNoOldLogBesideTheNewDatabase(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	db, err := OpenDB(live)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO marks VALUES ('only in the old log')`)
	require.NoError(t, err)
	oldLog, err := os.ReadFile(live + "-wal")
	require.NoError(t, err)
	require.NotEmpty(t, oldLog, "the row is still in the log, not in the database file")
	require.NoError(t, db.Close())

	backupDir := filepath.Join(filepath.Dir(live), "backups")
	const kept = "before-restore-20260301T020000.db"
	stageUnchecked(t, live, placeDB(t, "staged"))
	m := markerOf(t, live)
	m.Began, m.KeptAs = true, kept
	require.NoError(t, writeMarker(filepath.Join(restoreDir(live), pendingMarker), m))
	require.NoError(t, os.MkdirAll(backupDir, 0o755))
	require.NoError(t, os.Rename(live, filepath.Join(backupDir, kept)))
	require.NoError(t, os.WriteFile(live+"-wal", oldLog, 0o600))

	out, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)

	require.NoError(t, err)
	require.Empty(t, out.Error)
	assert.Equal(t, kept, out.KeptAs, "the resumed swap finishes under the name it began with")
	assert.NoFileExists(t, live+"-wal")
	moved, err := os.ReadFile(filepath.Join(backupDir, kept+"-wal"))
	require.NoError(t, err)
	assert.Equal(t, oldLog, moved, "the old log travels with the database it belongs to")
	restored, err := OpenDB(live)
	require.NoError(t, err)
	defer func() { require.NoError(t, restored.Close()) }()
	var marks []string
	rows, err := restored.Query(`SELECT v FROM marks`)
	require.NoError(t, err)
	for rows.Next() {
		var v string
		require.NoError(t, rows.Scan(&v))
		marks = append(marks, v)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	assert.Equal(t, []string{"staged"}, marks)
}

// A database set aside before its log could be folded in has rows only in the -wal beside it. Restoring that file
// "the same way" must bring those rows back, not the .db alone.
func TestPrepareRestore_AFileWithItsLogBesideIt_KeepsTheRowsInTheLog(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	db, err := OpenDB(live)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO marks VALUES ('only in the log')`)
	require.NoError(t, err)
	aside := filepath.Join(t.TempDir(), "before-restore-20260301T020000.db")
	require.NoError(t, copyFile(live, aside))
	require.NoError(t, copyFile(live+"-wal", aside+"-wal"))
	require.NoError(t, db.Close())
	target := placeDB(t, "current")

	cp, err := prepareFrom(t.Context(), target, aside)

	require.NoError(t, err)
	assert.Equal(t, []string{pendingLeft(cp.Path)}, leftIn(t, restoreDir(target)), "no log travels on beside the copy")
	staged, err := OpenDB(cp.Path)
	require.NoError(t, err)
	defer func() { require.NoError(t, staged.Close()) }()
	var marks int
	require.NoError(t, staged.QueryRow(`SELECT COUNT(*) FROM marks WHERE v = 'only in the log'`).Scan(&marks))
	assert.Equal(t, 1, marks)
}

func pendingLeft(path string) string { return filepath.Base(path) }

// elsewhere is a folder on another disk than the test's own, where a rename cannot take a file.
func elsewhere(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/dev/shm", "nexul-backups-")
	if err != nil {
		t.Skipf("needs a second file system: %v", err)
	}
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(dir)) })
	probe := filepath.Join(t.TempDir(), "probe")
	require.NoError(t, os.WriteFile(probe, nil, 0o600))
	if os.Rename(probe, filepath.Join(dir, "probe")) == nil {
		t.Skip("needs a second file system")
	}
	return dir
}

// The backups folder may be a link to another disk, which a rename cannot reach.
func TestSetAside_BackupsOnAnotherDisk_ARestoreAndARollbackStillSwap(t *testing.T) {
	t.Parallel()
	t.Run("a restore", func(t *testing.T) {
		t.Parallel()
		live := placeDB(t, "live")
		backupDir := filepath.Join(filepath.Dir(live), "backups")
		require.NoError(t, os.Symlink(elsewhere(t), backupDir))
		stageUnchecked(t, live, placeDB(t, "restored"))

		out, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)

		require.NoError(t, err)
		assert.Empty(t, out.Error)
		assert.Equal(t, "restored", markOf(t, live))
		assert.Equal(t, "live", markOf(t, filepath.Join(backupDir, out.KeptAs)))
	})
	t.Run("a rollback", func(t *testing.T) {
		t.Parallel()
		live := placeDB(t, "upgraded")
		backupDir := filepath.Join(filepath.Dir(live), "backups")
		require.NoError(t, os.Symlink(elsewhere(t), backupDir))
		older := placeDB(t, "before", `DELETE FROM schema_migrations WHERE version = '0202_instance_backups'`)
		require.NoError(t, copyFile(older, filepath.Join(backupDir, "nexul-v2-"+time.Now().UTC().Format("20060102T150405")+".db")))

		keptAs, err := RollBackUpgrade(t.Context(), live, time.Now().Add(-time.Minute))

		require.NoError(t, err)
		assert.Equal(t, "before", markOf(t, live))
		assert.Equal(t, "upgraded", markOf(t, filepath.Join(backupDir, keptAs)))
	})
}

// A restore that cannot set the live database aside changes nothing, or every start would fail on it from then on.
func TestApplyPendingRestore_ALiveDatabaseThatCannotBeMoved_StaysInService(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	backupDir := filepath.Join(filepath.Dir(live), "backups")
	require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "not mounted"), backupDir))
	stageUnchecked(t, live, placeDB(t, "restored"))

	out, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)

	require.NoError(t, err)
	assert.Contains(t, out.Error, "nothing was restored")
	assert.Empty(t, out.KeptAs)
	assert.Equal(t, "live", markOf(t, live))
	assert.Empty(t, leftIn(t, restoreDir(live)), "the next start is clean")
}

// stopMidSwap leaves a restore as a kill does once the live database is set aside.
func stopMidSwap(t *testing.T, live string) restoreMarker {
	t.Helper()
	backupDir := filepath.Join(filepath.Dir(live), "backups")
	m := markerOf(t, live)
	require.NoError(t, beginSwap(filepath.Join(restoreDir(live), pendingMarker), live, backupDir, &m))
	require.NoError(t, setAside(live, backupDir, m.KeptAs))
	return m
}

// The marker of a half-done swap says where the live database went; a second restore must not replace it.
func TestStageRestore_OverAHalfDoneSwap_IsRefusedUntilAStartFinishesIt(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	backupDir := filepath.Join(filepath.Dir(live), "backups")
	stageUnchecked(t, live, placeDB(t, "first"))
	m := stopMidSwap(t, live)
	second := RestoreDownloadPath(live)
	require.NoError(t, copyFile(placeDB(t, "second"), second))

	err := StageRestore(t.Context(), live, second, backups.RestoreRequest{Name: "second"})

	require.ErrorContains(t, err, "start the server, which finishes it")
	_, err = ApplyPendingRestore(t.Context(), unlocked(live), backupDir)
	require.NoError(t, err)
	assert.Equal(t, "first", markOf(t, live))
	assert.Equal(t, "live", markOf(t, filepath.Join(backupDir, m.KeptAs)))
	require.NoError(t, StageRestore(t.Context(), live, second, backups.RestoreRequest{Name: "second"}))
}

// Someone who copies a database to the empty path after a kill mid-swap must not have the start put it over the one
// that was set aside.
func TestApplyPendingRestore_ADatabasePutBackMidSwap_OverwritesNothingSetAside(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	backupDir := filepath.Join(filepath.Dir(live), "backups")
	stageUnchecked(t, live, placeDB(t, "restored"))
	m := stopMidSwap(t, live)
	require.NoError(t, copyFile(placeDB(t, "put back by hand"), live))

	out, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)

	require.NoError(t, err)
	assert.Equal(t, "restored", markOf(t, live))
	assert.Equal(t, "live", markOf(t, filepath.Join(backupDir, m.KeptAs)))
	assert.Equal(t, "put back by hand", markOf(t, filepath.Join(backupDir, out.KeptAs)))
}

func TestApplyPendingRestore_NoDatabaseButOneSetAside_RefusesToStartEmpty(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{beforeRestorePrefix, failedUpgradePrefix} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()
			live := placeDB(t, "live")
			backupDir := filepath.Join(filepath.Dir(live), "backups")
			name := freeName(backupDir, prefix)
			require.NoError(t, setAside(live, backupDir, name))

			_, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)

			require.ErrorContains(t, err, name, "the refusal names the file to put back")
			assert.NoFileExists(t, live)
		})
	}
}

func TestLockDatabase_HeldByAnother_RefusesAndNamesTheHolder(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	server, err := LockDatabase(t.Context(), live, "nexul-server v0.3.1")
	require.NoError(t, err)
	atOnce, cancel := context.WithCancel(t.Context())
	cancel()

	_, second := LockDatabase(atOnce, live, "nexul-server v0.3.2")
	_, rollback := RollBackUpgrade(atOnce, live, time.Now().Add(-time.Hour))

	require.ErrorContains(t, second, fmt.Sprintf("is in use by nexul-server v0.3.1 (pid %d) since", os.Getpid()))
	require.ErrorContains(t, rollback, "is in use by nexul-server v0.3.1")
	require.NoError(t, server.Release())
	next, err := LockDatabase(atOnce, live, "nexul-server v0.3.2")
	require.NoError(t, err)
	require.NoError(t, next.Release())
}

// A copy to another disk that a kill cut short is as large as the database, and nothing would ever read it.
func TestApplyPendingRestore_UnfinishedCopiesOfASetAsideDatabase_AreRemoved(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	backupDir := filepath.Join(filepath.Dir(live), "backups")
	require.NoError(t, os.MkdirAll(backupDir, 0o755))
	kept := []string{"before-restore-20260301T020000.db", "failed-upgrade-20260301T020000.db", "snapshot.db.tmp"}
	for _, name := range append(kept, "before-restore-20260302T020000.db.tmp", "failed-upgrade-20260302T020000.db.tmp", "failed-upgrade-20260302T020000.db-wal.tmp") {
		require.NoError(t, os.WriteFile(filepath.Join(backupDir, name), []byte("part"), 0o600))
	}

	_, err := ApplyPendingRestore(t.Context(), unlocked(live), backupDir)

	require.NoError(t, err)
	assert.Equal(t, kept, leftIn(t, backupDir))
}

// A large backup takes a restore command longer to copy than anything else waits for a lock.
func TestAwaitRestoreDir_ACommandStillCopying_TheStartWaitsForItToEnd(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "nexul.db")
	synctest.Test(t, func(t *testing.T) {
		copying, err := lockRestoreDir(t.Context(), dbPath, "nexul-server restore")
		require.NoError(t, err)
		_, err = lockRestoreDir(t.Context(), dbPath, "another command")
		require.ErrorContains(t, err, "nexul-server restore (pid ")
		began := time.Now()
		time.AfterFunc(3*time.Minute, func() { assert.NoError(t, copying.Release()) })

		held, err := awaitRestoreDir(t.Context(), dbPath, "a starting server")

		require.NoError(t, err)
		assert.GreaterOrEqual(t, time.Since(began), 3*time.Minute)
		require.NoError(t, held.Release())
	})
}

// A server that starts while the command waits for its answer clears the copy it takes for a leftover.
func TestStageRestore_TheCopyIsGone_SaysToRunTheRestoreAgain(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	cp, err := prepareFrom(t.Context(), live, placeDB(t, "restored"))
	require.NoError(t, err)
	(&BackupFiles{dbPath: live}).Sweep()

	err = StageRestore(t.Context(), live, cp.Path, backups.RestoreRequest{Name: "nexul.db", SHA256: cp.SHA256})

	require.ErrorContains(t, err, "run the restore again")
	assert.Empty(t, leftIn(t, restoreDir(live)))
}

// A log another program still writes to may have grown since a stop left its copy on the other disk.
func TestSetAside_ALogThatChangedSinceItsCopy_KeepsBoth(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath, backupDir := filepath.Join(dir, "nexul.db"), filepath.Join(dir, "backups")
	require.NoError(t, os.MkdirAll(backupDir, 0o755))
	kept := filepath.Join(backupDir, "before-restore-20260301T020000.db")
	require.NoError(t, os.WriteFile(kept+"-wal", []byte("as it was"), 0o600))
	require.NoError(t, os.WriteFile(dbPath+"-wal", []byte("as it is now"), 0o600))

	require.NoError(t, setAside(dbPath, backupDir, filepath.Base(kept)))

	assert.Equal(t, []string{filepath.Base(kept) + "-wal", filepath.Base(kept) + "-wal.1"}, leftIn(t, backupDir))
	assert.NoFileExists(t, dbPath+"-wal")
}

// A drill on a second machine, or a restore days later: the changes that were on trial when the copy was taken are past
// their deadline, and undoing one takes away a hostname someone has kept since.
func TestApplyPendingRestore_ChangesOnTrialInTheCopy_AreKeptAndNeverReverted(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	stageUnchecked(t, live, placeDB(t, "restored", `INSERT INTO dns_trials (id, exposure_id, label, state, deadline, settled_by, settled_at, created_at) VALUES
		('waiting', 'e1', 'shop.example.com', 'pending', 1700000060, '', 0, 1700000000),
		('half undone', 'e2', 'docs.example.com', 'reverting', 1700000060, '', 0, 1700000000),
		('undone', 'e3', 'old.example.com', 'reverted', 1700000060, 'alice', 1700000030, 1700000000)`))

	_, err := ApplyPendingRestore(t.Context(), unlocked(live), filepath.Join(filepath.Dir(live), "backups"))

	require.NoError(t, err)
	db, err := OpenDB(live)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	repo := New(db, testEncKey).DNS
	due, err := repo.DueTrials(t.Context(), time.Now())
	require.NoError(t, err)
	assert.Empty(t, due)
	for id, want := range map[string]string{"waiting": dns.TrialConfirmed, "half undone": dns.TrialConfirmed, "undone": dns.TrialReverted} {
		trial, err := repo.GetTrial(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, want, trial.State, id)
	}
	assert.Equal(t, []string{"system: dns trial kept by a restore half undone", "system: dns trial kept by a restore waiting"}, trialAudit(t, db))
	var offChain int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action LIKE 'dns trial%' AND chain_hash IS NULL`).Scan(&offChain))
	assert.Zero(t, offChain)
}

// trialAudit is the audit log's rows about trials, by what they say.
func trialAudit(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT actor_type || ': ' || action FROM audit_log WHERE action LIKE 'dns trial%' ORDER BY action`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []string
	for rows.Next() {
		var action string
		require.NoError(t, rows.Scan(&action))
		out = append(out, action)
	}
	require.NoError(t, rows.Err())
	return out
}

// The swap writes to the copy before any migration of this release has run on it.
func TestApplyPendingRestore_ACopyFromTheReleaseThatBroughtTrials_KeepsThem(t *testing.T) {
	t.Parallel()
	old := migrateBefore(t, "0263")
	_, err := old.ExecContext(t.Context(), `INSERT INTO dns_trials (id, exposure_id, label, state, deadline, created_at) VALUES ('waiting', 'e1', 'shop.example.com', 'pending', 1700000060, 1700000000)`)
	require.NoError(t, err)
	src := dbFile(t, old)
	require.NoError(t, old.Close())
	live := placeDB(t, "live")
	stageUnchecked(t, live, src)

	_, err = ApplyPendingRestore(t.Context(), unlocked(live), filepath.Join(filepath.Dir(live), "backups"))

	require.NoError(t, err)
	db, err := OpenDB(live)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	assert.Equal(t, []string{"system: dns trial kept by a restore waiting"}, trialAudit(t, db))
}

// A backup can be older than either table.
func TestApplyPendingRestore_ACopyFromBeforeTrials_IsStillRestored(t *testing.T) {
	t.Parallel()
	live := placeDB(t, "live")
	stageUnchecked(t, live, placeDB(t, "restored", `DROP TABLE dns_trials`, `INSERT INTO backup_settings (id, instance_id, updated_at) VALUES (1, 'aaaaaaaa', 0)`))

	_, err := ApplyPendingRestore(t.Context(), unlocked(live), filepath.Join(filepath.Dir(live), "backups"))

	require.NoError(t, err)
	db, err := OpenDB(live)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	var id string
	require.NoError(t, db.QueryRow(`SELECT instance_id FROM backup_settings`).Scan(&id))
	assert.NotEqual(t, "aaaaaaaa", id)
}
