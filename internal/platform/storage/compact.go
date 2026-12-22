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

// compactMarker is in the backups folder from before a compaction until it has done its work, so one that was killed,
// or that failed, is not begun again by every start after it.
const compactMarker = "compaction-tried"

// compaction is when a start rewrites the database without its free pages.
type compaction struct {
	// minFree is the least free space worth a rewrite, which costs a full copy to give back little.
	minFree int64
	// maxLive and within bound a start that upgrades nothing: whatever waits for the server to answer, the installer
	// first with three minutes, does not know that this one takes longer. An upgrade's wait is sized by its rehearsal.
	maxLive int64
	within  time.Duration
	// leave is what stays free on the disk, whose every write fails once it is full.
	leave int64
	// retry is how long a compaction that did not finish is left alone.
	retry time.Duration
}

var startCompaction = compaction{minFree: 64 << 20, maxLive: 2 << 30, within: time.Minute, leave: 1 << 30, retry: 7 * 24 * time.Hour}

// CompactAtStart gives back the database's free pages when they are a quarter of the file and at least 64 MiB, as a
// purge or a migration that deleted much leaves them. It needs the database to itself, so it runs before anything
// serves; begins is called when it is about to. Whatever goes wrong costs only disk space, so it is logged and the start
// goes on: SQLite writes the copy to its log and folds that in afterwards, and a kill at any moment leaves the database
// as it was or compacted.
func CompactAtStart(ctx context.Context, db *sql.DB, dbPath string, upgraded bool, begins func(), log *slog.Logger) {
	startCompaction.atStart(ctx, db, dbPath, upgraded, begins, log)
}

func (c compaction) atStart(ctx context.Context, db *sql.DB, dbPath string, upgraded bool, begins func(), log *slog.Logger) {
	before, err := readSpace(ctx, db)
	if err != nil {
		log.Warn("the database was not compacted", "error", err)
		return
	}
	if !c.worthIt(before) {
		return
	}
	log = log.With("free_mb", before.free>>20, "live_mb", before.live>>20)
	marker := filepath.Join(filepath.Dir(dbPath), "backups", compactMarker)
	if why := c.skip(before, dbPath, marker, upgraded); why != "" {
		log.Info("the database was not compacted", "why", why)
		return
	}
	begins()
	if !upgraded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.within)
		defer cancel()
	}
	at := time.Now()
	if err := leaveMarker(marker); err != nil {
		log.Warn("the database was not compacted", "error", err)
		return
	}
	// What the file holds now decides, not the error: a rewrite that ends as its time does is done and says it was cut off.
	err = rewrite(ctx, db)
	after, readErr := readSpace(context.WithoutCancel(ctx), db)
	if readErr != nil || c.worthIt(after) {
		log.Warn("the database was not compacted; the next try is in a week or at the next upgrade", "error", errors.Join(err, readErr))
		return
	}
	if err := os.Remove(marker); err != nil {
		log.Warn("clear the compaction marker", "error", err)
	}
	log.Info("compacted the database", "took", time.Since(at).Round(time.Millisecond), "live_mb_after", after.live>>20)
}

func (c compaction) worthIt(s space) bool { return s.free >= c.minFree && s.free*4 >= s.free+s.live }

// skip is why a database worth compacting is left alone, or "".
func (c compaction) skip(s space, dbPath, marker string, upgraded bool) string {
	if !upgraded && s.live > c.maxLive {
		return fmt.Sprintf("it holds more than %d MB, so a start could outlast what waits for it; the next upgrade compacts it", c.maxLive>>20)
	}
	if tried, err := os.Stat(marker); !upgraded && err == nil && time.Since(tried.ModTime()) < c.retry {
		return "an earlier try did not finish; the next is a week after it, or at the next upgrade"
	}
	return c.noRoom(s.live, filepath.Dir(dbPath), tempDir())
}

// noRoom is why the disks can't take the rewrite, or "": one copy of what the database holds goes to the temporary
// folder and a second to the log beside the database, and leave stays free.
func (c compaction) noRoom(live int64, dir, temp string) string {
	needs := map[string]int64{dir: live + c.leave, temp: live + c.leave}
	if same, err := osfile.SameDisk(dir, temp); err != nil || same {
		needs[dir] += live
	}
	for path, need := range needs {
		free, err := osfile.Free(path)
		if err != nil {
			return fmt.Sprintf("the free space in %s can't be read: %v", path, err)
		}
		if free < need {
			return fmt.Sprintf("%s has %d MB free and it takes %d MB", path, free>>20, need>>20)
		}
	}
	return ""
}

// tempDir is the folder SQLite writes its temporary files in: the first of its own list it can write to.
func tempDir() string {
	for _, dir := range []string{os.Getenv("SQLITE_TMPDIR"), os.Getenv("TMPDIR"), "/var/tmp", "/usr/tmp", "/tmp"} {
		if dir == "" {
			continue
		}
		f, err := os.CreateTemp(dir, "nexul-")
		if err != nil {
			continue
		}
		_ = f.Close()           //nolint:errcheck // an empty file made only to learn that it can be
		_ = os.Remove(f.Name()) //nolint:errcheck // an empty file left in a temporary folder harms nothing
		return dir
	}
	return os.TempDir()
}

func leaveMarker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return fmt.Errorf("mark the compaction: %w", err)
	}
	// An earlier try's marker keeps its time when it is written with nothing again.
	now := time.Now()
	return os.Chtimes(path, now, now)
}

func rewrite(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, "VACUUM")
	if err != nil {
		err = fmt.Errorf("compact the database: %w", err)
	}
	// Under WAL the rewritten pages sit in the log until a checkpoint copies them back and truncates it; after a failed
	// rewrite it only truncates what that left.
	if _, cerr := db.ExecContext(context.WithoutCancel(ctx), "PRAGMA wal_checkpoint(TRUNCATE)"); cerr != nil {
		err = errors.Join(err, fmt.Errorf("checkpoint the compacted database: %w", cerr))
	}
	return err
}

// space is what a database's pages hold, in bytes.
type space struct{ live, free int64 }

func readSpace(ctx context.Context, db *sql.DB) (space, error) {
	var pageSize, pages, free int64
	// hand-written: pragmas, which sqlc cannot express
	err := db.QueryRowContext(ctx, `SELECT page_size, page_count, freelist_count FROM pragma_page_size, pragma_page_count, pragma_freelist_count`).Scan(&pageSize, &pages, &free)
	if err != nil {
		return space{}, fmt.Errorf("read the database's page counts: %w", err)
	}
	return space{live: (pages - free) * pageSize, free: free * pageSize}, nil
}
