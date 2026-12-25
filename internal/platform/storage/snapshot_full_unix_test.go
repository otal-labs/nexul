//go:build unix

package storage

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cappedSnapshotEnv = "NEXUL_TEST_CAPPED_SNAPSHOT_DB"

// A snapshot that runs out of room must not leave its partial file on the database's own disk, where it would keep
// the disk full until the next night's backup. The copy is cut short by a file size limit, which only a process of
// its own can take on without capping every other test's files.
func TestSnapshot_OutOfRoom_LeavesNoPartialFile(t *testing.T) {
	if dbPath := os.Getenv(cappedSnapshotEnv); dbPath != "" {
		snapshotUnderAFileSizeLimit(t, dbPath)
		return
	}
	dbPath := placeDB(t, "larger than the limit", `CREATE TABLE ballast (b BLOB)`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 24) INSERT INTO ballast SELECT randomblob(1048576) FROM n`)
	info, err := os.Stat(dbPath)
	require.NoError(t, err)
	require.Greater(t, info.Size(), int64(16<<20))

	cmd := exec.Command(os.Args[0], "-test.run=^TestSnapshot_OutOfRoom_LeavesNoPartialFile$", "-test.count=1")
	cmd.Env = append(os.Environ(), cappedSnapshotEnv+"="+dbPath)
	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
	assert.Empty(t, leftIn(t, filepath.Join(filepath.Dir(dbPath), "backups")), "nothing of the copy is left once the limit is gone either")
}

func snapshotUnderAFileSizeLimit(t *testing.T, dbPath string) {
	// Ignored, a write past the limit fails with an error, as a full disk does, where the signal would end the process.
	signal.Ignore(syscall.SIGXFSZ)
	require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 8 << 20, Max: 8 << 20}))
	db, err := OpenDB(dbPath)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()

	_, err = (&BackupFiles{db: db, dbPath: dbPath}).Snapshot(t.Context())

	require.Error(t, err, "the copy is larger than the limit")
	assert.Empty(t, leftIn(t, filepath.Join(filepath.Dir(dbPath), "backups")))
}

const fullDiskRestoreEnv = "NEXUL_TEST_FULL_DISK_RESTORE_DB"

// A disk too full to note that the swap has begun has not touched the live database, so the server starts on it, and
// dropping the staged copy gives the disk its room back.
func TestApplyPendingRestore_DiskFull_DropsTheCopyAndStartsOnTheLiveDatabase(t *testing.T) {
	if dbPath := os.Getenv(fullDiskRestoreEnv); dbPath != "" {
		signal.Ignore(syscall.SIGXFSZ)
		var room syscall.Rlimit
		require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &room))
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 0, Max: room.Max}))
		out, err := ApplyPendingRestore(t.Context(), unlocked(dbPath), filepath.Join(filepath.Dir(dbPath), "backups"))
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &room)) // a coverage build writes its counts as it exits
		require.NoError(t, err)
		require.Contains(t, out.Error, "nothing was restored")
		return
	}
	live := placeDB(t, "live")
	stageUnchecked(t, live, placeDB(t, "restored"))
	cmd := exec.Command(os.Args[0], "-test.run=^TestApplyPendingRestore_DiskFull_DropsTheCopyAndStartsOnTheLiveDatabase$", "-test.count=1")
	cmd.Env = append(os.Environ(), fullDiskRestoreEnv+"="+live)

	out, err := cmd.CombinedOutput()

	require.NoError(t, err, string(out))
	assert.Equal(t, "live", markOf(t, live))
	assert.Empty(t, leftIn(t, restoreDir(live)))
}

const fullDiskStartEnv = "NEXUL_TEST_FULL_DISK_START_DB"

// SQLite's own words for it, "disk I/O error (4874)", send an owner looking for a broken disk.
func TestNameFullDisk_AStartThatCannotGrowItsFiles_SaysSoOnlyOnAFullDisk(t *testing.T) {
	if dbPath := os.Getenv(fullDiskStartEnv); dbPath != "" {
		signal.Ignore(syscall.SIGXFSZ)
		var room syscall.Rlimit
		require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &room))
		db, err := OpenDB(dbPath)
		require.NoError(t, err)
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 0, Max: room.Max}))
		failed := Migrate(db)
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &room)) // a coverage build writes its counts as it exits
		require.ErrorContains(t, failed, "disk I/O error")
		left := func(n int64) func(string) (int64, error) { return func(string) (int64, error) { return n, nil } }
		require.ErrorContains(t, nameFullDisk(dbPath, failed, left(4096)), "the disk that holds "+filepath.Dir(dbPath)+" is full")
		require.Equal(t, failed, nameFullDisk(dbPath, failed, left(1<<30)), "a disk with room has another fault")
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestNameFullDisk_AStartThatCannotGrowItsFiles_SaysSoOnlyOnAFullDisk$", "-test.count=1")
	cmd.Env = append(os.Environ(), fullDiskStartEnv+"="+placeDB(t, "live"))
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}
