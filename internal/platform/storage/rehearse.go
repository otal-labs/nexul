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
	if !exists(dir) { // root rehearses, and the server's own user writes its snapshot here next
		if err := errors.Join(os.MkdirAll(dir, 0o700), osfile.CopyOwner(filepath.Dir(dbPath), dir)); err != nil {
			return r, fmt.Errorf("create %s: %w", dir, err)
		}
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
	copyPath := filepath.Join(dir, rehearsalPrefix+time.Now().UTC().Format("20060102T150405")+".db")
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
	start := time.Now()
	if err := applyPending(db, pending, func(int, int) {}); err != nil {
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

// compactMinFree is the least free space Compact rewrites the file for: below it a rewrite costs a full copy of the
// database to give back little.
const compactMinFree = 64 << 20

// Compact rewrites the database without its free pages when they hold a quarter of the file and at least 64 MiB, as
// a migration that deleted much leaves them (0267 freed 690 MB of a 1.7 GB file), and returns the bytes given back:
// 0 when it left the file alone. It needs the database to itself, so it runs at start, before anything serves.
func Compact(ctx context.Context, db *sql.DB) (int64, error) {
	pageSize, pages, free, err := pageCounts(ctx, db)
	if err != nil {
		return 0, err
	}
	if free*pageSize < compactMinFree || free*4 < pages {
		return 0, nil
	}
	if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
		return 0, fmt.Errorf("compact the database: %w", err)
	}
	// Under WAL the rewritten pages sit in the log until a checkpoint copies them back and truncates the file.
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return 0, fmt.Errorf("checkpoint the compacted database: %w", err)
	}
	_, after, _, err := pageCounts(ctx, db)
	if err != nil {
		return 0, err
	}
	return (pages - after) * pageSize, nil
}

func pageCounts(ctx context.Context, db *sql.DB) (pageSize, pages, free int64, err error) {
	// hand-written: pragmas, which sqlc cannot express
	for _, p := range []struct {
		pragma string
		dest   *int64
	}{{"page_size", &pageSize}, {"page_count", &pages}, {"freelist_count", &free}} {
		if err := db.QueryRowContext(ctx, "PRAGMA "+p.pragma).Scan(p.dest); err != nil {
			return 0, 0, 0, fmt.Errorf("read %s: %w", p.pragma, err)
		}
	}
	return pageSize, pages, free, nil
}
