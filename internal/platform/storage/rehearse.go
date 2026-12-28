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
	if err := forgetEarlierRehearsals(dir); err != nil {
		return r, err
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
	if err := checkBulkRoom(db, pending, 0, osfile.Free); err != nil {
		return r, err
	}
	applied, err := appliedCount(db)
	if err != nil {
		return r, err
	}
	start := time.Now()
	if err := applyPending(db, pending, false, func(int, int, string) {}); err != nil {
		return r, err
	}
	r.Applied, r.Took = len(pending), time.Since(start)
	if r.Violations, err = CheckInvariants(ctx, db, false); err != nil || r.Applied == 0 {
		return r, err
	}
	note := fmt.Appendf(nil, rehearsalNoteFormat, version, applied, r.Applied)
	if err := osfile.WriteFile(filepath.Join(dir, rehearsalNote), note, 0o600); err != nil {
		slog.Warn("the rehearsal passed but can't say so, so the next start checks as if there had been none", "error", err)
	}
	return r, nil
}

// forgetEarlierRehearsals removes the note of one that passed, and the copy, as large as the database, of one killed halfway.
func forgetEarlierRehearsals(dir string) error {
	stale, err := filepath.Glob(filepath.Join(dir, rehearsalPrefix+"*"))
	if err != nil {
		return fmt.Errorf("list earlier rehearsals: %w", err)
	}
	for _, path := range stale {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove an earlier rehearsal: %w", err)
		}
	}
	return forgetRehearsal(dir)
}

// rehearsalNote is what a rehearsal that passed leaves the start after it: the release, the migrations the database held
// and those it applied to the copy.
const (
	rehearsalNote       = "rehearsed"
	rehearsalNoteFormat = "%s\n%d\n%d\n"
	// rehearsalHolds is how long the note counts: a release that went on serving for longer has written rows no rehearsal saw.
	rehearsalHolds = time.Hour
)

// forgetRehearsal removes the note if there is one.
func forgetRehearsal(dir string) error {
	if err := os.Remove(filepath.Join(dir, rehearsalNote)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove an earlier rehearsal's note: %w", err)
	}
	return nil
}

// takeRehearsalNote reports whether release version was just seen to migrate a copy of db as it is now. It uses the note
// up, since a start that fails is no longer the one rehearsed.
func takeRehearsalNote(db *sql.DB, dir, version string, pending int) (bool, error) {
	path := filepath.Join(dir, rehearsalNote)
	info, err := os.Stat(path)
	if err != nil {
		return false, nil //nolint:nilerr // without a note to read, the start checks as if there had been no rehearsal
	}
	note, err := os.ReadFile(path)
	if err := errors.Join(err, forgetRehearsal(dir)); err != nil {
		slog.Warn("a rehearsal's note can't be used, so this start checks after every migration", "error", err)
		return false, nil
	}
	applied, err := appliedCount(db)
	if err != nil {
		return false, err
	}
	return string(note) == fmt.Sprintf(rehearsalNoteFormat, version, applied, pending) && time.Since(info.ModTime()) < rehearsalHolds, nil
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
