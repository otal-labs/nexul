package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// failedUpgradePrefix names a database an upgrade was rolled back from, kept so the failure can be looked into. It is
// outside backupPrefix, so the keep-five prune and the downgrade guard never take it for a snapshot.
const failedUpgradePrefix = "failed-upgrade-"

// RollBackUpgrade puts back the snapshot an upgrade took before its first migration when the database at dbPath has
// moved past it, and returns the name the database it replaced is kept under in the backups folder. The snapshot is
// the one an interrupted start left its marker on, else the newest one version's start took since since (zero: none
// counts), whose marker is gone once its migrations committed. It returns "" when the upgrade never committed a
// migration, so there is nothing to undo. No server may have the database open.
func RollBackUpgrade(dbPath, version string, since time.Time) (keptAs string, err error) {
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	staged := dbPath + ".rollback"
	// A rollback stopped between setting the database aside and renaming the snapshot in finishes the rename.
	if !exists(dbPath) && exists(staged) {
		return "", finishRollBack(staged, dbPath, dir)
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
	if err := copyFile(snapshot, staged); err != nil {
		discardCopy(staged)
		return "", err
	}
	keptAs = failedUpgradePrefix + time.Now().UTC().Format("20060102T150405") + ".db"
	if err := setAside(dbPath, dir, keptAs); err != nil {
		discardCopy(staged)
		return "", err
	}
	return keptAs, finishRollBack(staged, dbPath, dir)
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
	if err := os.Rename(staged, dbPath); err != nil {
		return fmt.Errorf("put the snapshot back: %w", err)
	}
	if err := syncDir(filepath.Dir(dbPath)); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, upgradeMarker)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear the upgrade marker: %w", err)
	}
	return nil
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
