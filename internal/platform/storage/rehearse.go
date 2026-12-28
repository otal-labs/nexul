package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// Rehearsal is what migrating a copy of a database found: how many migrations ran, how long they took, and the
// invariants the migrated copy breaks.
type Rehearsal struct {
	Applied    int
	Took       time.Duration
	Violations []Violation
}

// rehearsalPrefix names the copy a rehearsal migrates. It is outside backupPrefix, so the keep-five prune and the
// downgrade guard never take it for a snapshot.
const rehearsalPrefix = "rehearsal-"

// Rehearse migrates a copy of the database at dbPath as this binary would at its start, then removes the copy. The
// database itself is only read, so a server may be running on it. An error names the migration that failed.
func Rehearse(ctx context.Context, dbPath, version string) (r Rehearsal, err error) {
	if _, err := os.Stat(dbPath); err != nil {
		return r, fmt.Errorf("no database at %s: %w", dbPath, err)
	}
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return r, fmt.Errorf("create %s: %w", dir, err)
	}
	// A rehearsal killed halfway leaves a copy as large as the database; nothing else removes it.
	stale, err := filepath.Glob(filepath.Join(dir, rehearsalPrefix+"*"))
	if err != nil {
		return r, fmt.Errorf("list earlier rehearsals: %w", err)
	}
	for _, path := range stale {
		if err := os.Remove(path); err != nil {
			return r, fmt.Errorf("remove an earlier rehearsal: %w", err)
		}
	}
	r, err = rehearseOn(ctx, dbPath, dir, version, referencesCheck)
	if !errors.Is(err, errBrokenReference) {
		return r, err
	}
	// Told only at the end, so which migration broke it takes a second copy; the upgrade is stopped either way.
	if _, named := rehearseOn(ctx, dbPath, dir, version, afterEach); errors.Is(named, errBrokenReference) {
		return r, named
	}
	return r, err
}

func rehearseOn(ctx context.Context, dbPath, dir, version string, check func([]string, int) func(*sql.Tx) error) (r Rehearsal, err error) {
	copyPath := filepath.Join(dir, rehearsalPrefix+time.Now().UTC().Format("20060102T150405.000")+".db")
	defer discardCopy(copyPath)
	if err := copyLive(ctx, dbPath, copyPath); err != nil {
		return r, err
	}
	db, err := OpenDB(copyPath)
	if err != nil {
		return r, err
	}
	defer func() {
		err = errors.Join(err, db.Close())
	}()
	if err := ensureMigrationsTable(db); err != nil {
		return r, err
	}
	if err := checkNotNewer(db, dir, version); err != nil {
		return r, err
	}
	pending, err := Pending(db)
	if err != nil {
		return r, err
	}
	if err := checkBulkRoom(db, pending, 0, osfile.Free); err != nil {
		return r, err
	}
	start := time.Now()
	if err := applyPending(db, pending, check, func(int, int, string) {}); err != nil {
		return r, err
	}
	r.Applied, r.Took = len(pending), time.Since(start)
	r.Violations, err = CheckInvariants(ctx, db, false)
	return r, err
}

// copyLive writes a consistent copy of a database a server may be writing to.
func copyLive(ctx context.Context, dbPath, copyPath string) (err error) {
	live, err := OpenDB(dbPath)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, live.Close())
	}()
	if _, err := live.ExecContext(ctx, "VACUUM INTO ?", copyPath); err != nil {
		return fmt.Errorf("copy %s: %w", filepath.Base(dbPath), err)
	}
	return nil
}
