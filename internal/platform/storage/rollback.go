package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// failedUpgradePrefix names a database an upgrade was rolled back from, kept so the failure can be looked into. It is
// outside backupPrefix, so the keep-five prune and the downgrade guard never take it for a snapshot.
const failedUpgradePrefix = "failed-upgrade-"

// rollbackSuffix names, beside the database, the copy of the snapshot a rollback is about to swap in.
const rollbackSuffix = ".rollback"

// RollBackUpgrade puts back the snapshot an upgrade took before its first migration when the database at dbPath has
// moved past it, and returns the name the database it replaced is kept under in the backups folder. The snapshot is
// the one an interrupted start left its marker on, else the newest one version's start took since since (zero: none
// counts), whose marker is gone once its migrations committed. It returns "" when the upgrade never committed a
// migration, so there is nothing to undo. It refuses while a server or another rollback has the database.
func RollBackUpgrade(ctx context.Context, dbPath, version string, since time.Time) (keptAs string, err error) {
	lock, err := LockDatabase(ctx, dbPath, "nexul-server rollback")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	staged := dbPath + rollbackSuffix
	if err := refuseMidSwap(dbPath); err != nil {
		return "", err
	}
	if !exists(dbPath) && exists(staged) {
		return resumeRollBack(dbPath, dir)
	}
	applied, err := countApplied(dbPath)
	if err != nil {
		return "", err
	}
	snapshot := interruptedUpgradeSnapshot(dir, applied)
	if snapshot == "" {
		if snapshot, err = startSnapshot(dir, version, since, applied); snapshot == "" {
			return "", err
		}
	}
	if err := errors.Join(copyFile(snapshot, staged), makeLike(dbPath, staged)); err != nil {
		discardCopy(staged)
		return "", err
	}
	keptAs = freeName(dir, failedUpgradePrefix)
	if err := setAside(dbPath, dir, keptAs); err != nil {
		discardCopy(staged)
		return "", err
	}
	return keptAs, finishRollBack(staged, dbPath, dir)
}

// resumeRollBack finishes a rollback stopped after it set the database aside: the snapshot's copy was whole by then.
// A write-ahead log the stop left behind follows its database, or SQLite would replay it onto the snapshot.
func resumeRollBack(dbPath, dir string) (keptAs string, err error) {
	names, err := databaseNames(dir, failedUpgradePrefix)
	if err != nil {
		return "", err
	}
	if len(names) > 0 {
		keptAs = names[len(names)-1]
	}
	logOf := keptAs
	if logOf == "" || exists(filepath.Join(dir, logOf+"-wal")) {
		logOf = freeName(dir, failedUpgradePrefix)
	}
	if err := setAside(dbPath, dir, logOf); err != nil {
		return "", err
	}
	return keptAs, finishRollBack(dbPath+rollbackSuffix, dbPath, dir)
}

// makeLike gives path the owner and mode of like, before it takes its place: root runs a rollback, and the service's
// own user opens what it leaves, also when it is killed before anything hands the files over.
func makeLike(like, path string) error {
	info, err := os.Stat(like)
	if err != nil {
		return err
	}
	return errors.Join(os.Chmod(path, info.Mode().Perm()), osfile.CopyOwner(like, path))
}

// guardEmpty stops a start from making an empty database at dbPath while the real one sits beside it: it finishes a
// rollback cut short between its renames, and refuses when a database was set aside and nothing took its place.
func guardEmpty(dbPath, dir string) error {
	staged := dbPath + rollbackSuffix
	if exists(dbPath) {
		// A rollback killed before its swap leaves a copy that no longer holds everything once this start serves.
		if !exists(staged) {
			return nil
		}
		if err := os.Remove(staged); err != nil {
			return fmt.Errorf("remove a rollback's unused copy: %w", err)
		}
		return nil
	}
	if exists(staged) {
		keptAs, err := resumeRollBack(dbPath, dir)
		if err != nil {
			return fmt.Errorf("finish an upgrade's rollback that was cut short: %w", err)
		}
		slog.Warn("finished an upgrade's rollback that was cut short", "kept_as", keptAs)
		return nil
	}
	names, err := databaseNames(dir, beforeRestorePrefix, failedUpgradePrefix)
	if err != nil || len(names) == 0 {
		return err
	}
	aside := filepath.Join(dir, names[len(names)-1])
	return fmt.Errorf("there is no database at %s, but %s was set aside from there, and starting now would make an empty instance; "+
		"put a database back with `nexul server restore <file>`, or move the %s* and %s* files out of %s to start empty",
		dbPath, aside, beforeRestorePrefix, failedUpgradePrefix, dir)
}

// startSnapshot is the newest snapshot version's start took at or after since, when it holds fewer migrations than
// the database's applied.
func startSnapshot(dir, version string, since time.Time, applied int) (string, error) {
	if since.IsZero() {
		return "", nil
	}
	names, err := filepath.Glob(filepath.Join(dir, backupPrefix+version+"-*.db"))
	if err != nil {
		return "", err
	}
	newest, newestAt := "", since
	for _, name := range names {
		if info, err := os.Stat(name); err == nil && !info.ModTime().Before(newestAt) {
			newest, newestAt = name, info.ModTime()
		}
	}
	if newest == "" {
		return "", nil
	}
	held, err := countApplied(newest)
	if err != nil || held >= applied {
		return "", err
	}
	return newest, nil
}

func finishRollBack(staged, dbPath, dir string) error {
	if err := osfile.Rename(staged, dbPath); err != nil {
		return fmt.Errorf("put the snapshot back: %w", err)
	}
	if err := syncDir(filepath.Dir(dbPath)); err != nil {
		return err
	}
	return clearUpgradeMarker(dir)
}

// countApplied reads how many migrations the database at dbPath holds, without creating it when it is missing.
func countApplied(dbPath string) (n int, err error) {
	if !exists(dbPath) {
		return 0, fmt.Errorf("no database at %s", dbPath)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", dbPath, err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	// hand-written: schema_migrations is created outside the migrations sqlc reads, so it has no generated query
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count applied migrations: %w", err)
	}
	return n, nil
}
