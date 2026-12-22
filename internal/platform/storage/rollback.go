package storage

import (
	"cmp"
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
// the one with the fewest migrations taken since since (zero: none counts), else the one an interrupted start left its
// marker on. Whichever release took it: an upgrade cut short and then made again to a later release has one snapshot for
// each, and the release from before opens only the first, while the marker names the last. It returns "" when the
// upgrade never committed a migration, so there is nothing to undo. It refuses while a server or another rollback has
// the database.
func RollBackUpgrade(ctx context.Context, dbPath string, since time.Time) (keptAs string, err error) {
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
	snapshot, err := snapshotSince(dir, since, applied)
	if err != nil {
		return "", err
	}
	if snapshot == "" {
		snapshot = interruptedUpgradeSnapshot(dir, applied)
	}
	if snapshot == "" {
		return "", nil
	}
	if err := copyLike(snapshot, staged, dbPath); err != nil {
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
	logOf := cmp.Or(keptAs, freeName(dir, failedUpgradePrefix))
	if err := setAside(dbPath, dir, logOf); err != nil {
		return "", err
	}
	return keptAs, finishRollBack(dbPath+rollbackSuffix, dbPath, dir)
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

// snapshotSince is, of the snapshots taken at or after since, the one with the fewest migrations, and of several the
// newest: what a restore in between put in service, not what it replaced. It is "" unless it holds fewer than applied.
// When one was taken is the time in its name, since a file copied into the folder later is no newer for it.
func snapshotSince(dir string, since time.Time, applied int) (string, error) {
	if since.IsZero() {
		return "", nil
	}
	names, err := snapshotNames(dir)
	if err != nil {
		return "", err
	}
	oldest, held, takenAt := "", applied, time.Time{}
	for _, name := range names {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || stampOf(name).Before(since.Truncate(time.Second)) {
			continue
		}
		n, err := countApplied(path)
		if err != nil {
			return "", err
		}
		if n < held || (oldest != "" && n == held && info.ModTime().After(takenAt)) {
			oldest, held, takenAt = path, n, info.ModTime()
		}
	}
	return oldest, nil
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
