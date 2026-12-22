package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// compactMarker is in the backups folder from before a compaction until it has done its work, so one that was killed,
// or that failed, is not begun again by every start after it.
const compactMarker = "compaction-tried"

// compactScratch is the folder beside the database that a compaction writes its temporary files in.
const compactScratch = ".nexul-compacting"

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
	// speed is how many bytes a second the disk under a folder takes.
	speed func(dir string) (float64, error)
}

var startCompaction = compaction{minFree: 64 << 20, maxLive: 2 << 30, within: time.Minute, leave: 1 << 30, retry: 7 * 24 * time.Hour, speed: writeSpeed}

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
	marker := filepath.Join(filepath.Dir(dbPath), "backups", compactMarker)
	scratch := filepath.Join(filepath.Dir(dbPath), compactScratch)
	_ = os.RemoveAll(scratch) //nolint:errcheck // what a killed one left, seldom there; making it again below reports a folder that can't be used
	if !c.worthIt(before) {
		// A try that was killed once its rewrite was in the log has done its work, so its mark goes.
		_ = os.Remove(marker) //nolint:errcheck // seldom there; one that stays only puts the next compaction off
		return
	}
	log = log.With("free_mb", before.free>>20, "live_mb", before.live>>20)
	if why := c.skip(before, dbPath, marker, upgraded); why != "" {
		log.Info("the database was not compacted", "why", why)
		return
	}
	if err := errors.Join(leaveMarker(marker), os.Mkdir(scratch, 0o700)); err != nil {
		log.Warn("the database was not compacted", "error", err)
		return
	}
	defer func() { _ = os.RemoveAll(scratch) }() //nolint:errcheck // the next start removes it
	if why := c.tooSlow(before.live, scratch, upgraded); why != "" {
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
	// What the file holds now decides, not the error: a rewrite that ends as its time does is done and says it was cut off.
	held, err := rewrite(ctx, db, scratch)
	after, readErr := readSpace(context.WithoutCancel(ctx), db)
	if readErr != nil || c.worthIt(after) {
		log.Warn("the database was not compacted; the next try is in a week or at the next upgrade", "error", errors.Join(err, readErr))
		return
	}
	if err := os.Remove(marker); err != nil {
		log.Warn("clear the compaction marker", "error", err)
	}
	if held {
		log.Info("the database is rewritten, but something reading it keeps the file at its full size until a later checkpoint")
		return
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
		return "an earlier try did not finish, or its disk was too slow; the next is a week after it, or at the next upgrade"
	}
	return c.noRoom(s.live, filepath.Dir(dbPath))
}

// noRoom is why the disk can't take the rewrite, or "": one copy of what the database holds goes to the scratch folder and
// a second to the log, both beside the database, and leave stays free.
func (c compaction) noRoom(live int64, dir string) string {
	need := 2*live + c.leave
	free, err := osfile.Free(dir)
	if err != nil {
		return fmt.Sprintf("the free space in %s can't be read: %v", dir, err)
	}
	if free < need {
		return fmt.Sprintf("%s has %d MB free and it takes %d MB", dir, free>>20, need>>20)
	}
	return ""
}

// tooSlow is why the disk can't write what the database holds twice, to the log and back, within the time a start has, or
// "". The deadline alone does not hold a start to it: it cuts off the copy, never the writes that follow.
func (c compaction) tooSlow(live int64, dir string, upgraded bool) string {
	if upgraded {
		return ""
	}
	speed, err := c.speed(dir)
	if err != nil {
		return fmt.Sprintf("the disk's speed can't be measured: %v", err)
	}
	if need := time.Duration(float64(2*live) / speed * float64(time.Second)); need > c.within {
		return fmt.Sprintf("the disk writes %.0f MB a second, so it would take %s of the %s a start has; the next try is in a week or at the next upgrade",
			speed/(1<<20), need.Round(time.Second), c.within)
	}
	return ""
}

// writeSpeed is how many bytes a second the disk under dir takes, flushed, from at most 32 MB and about a second of it.
func writeSpeed(dir string) (float64, error) {
	path := filepath.Join(dir, "speed")
	f, err := createNew(path)
	if err != nil {
		return 0, err
	}
	chunk := make([]byte, 1<<20)
	_, _ = rand.Read(chunk) // random, so a disk that compresses gains nothing
	at, wrote := time.Now(), 0
	for wrote < 32<<20 && time.Since(at) < time.Second {
		n, werr := f.Write(chunk)
		wrote += n
		if err = errors.Join(werr, f.Sync()); err != nil {
			break
		}
	}
	took := time.Since(at)
	return float64(wrote) / took.Seconds(), errors.Join(err, f.Close(), os.Remove(path))
}

func leaveMarker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := writeFileSynced(path, nil); err != nil {
		return fmt.Errorf("mark the compaction: %w", err)
	}
	return syncDir(filepath.Dir(path))
}

// rewrite copies the database without its free pages, by way of the scratch folder, and says whether something reading it
// kept the file from shrinking yet.
func rewrite(ctx context.Context, db *sql.DB, scratch string) (held bool, err error) {
	after := context.WithoutCancel(ctx)
	// SQLite's own choice, /tmp, may be memory. The setting is the process's, so it is taken back before anything serves.
	if err := tempFolder(ctx, db, scratch); err != nil {
		return false, err
	}
	_, err = db.ExecContext(ctx, "VACUUM")
	if err != nil {
		err = fmt.Errorf("compact the database: %w", err)
	}
	err = errors.Join(err, tempFolder(after, db, ""))
	// Under WAL the rewritten pages sit in the log until a checkpoint copies them back and truncates it; after a failed
	// rewrite it only truncates what that left.
	var logged, copied int
	// hand-written: a pragma, which sqlc cannot express
	if cerr := db.QueryRowContext(after, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&held, &logged, &copied); cerr != nil {
		err = errors.Join(err, fmt.Errorf("checkpoint the compacted database: %w", cerr))
	}
	return held, err
}

// tempFolder has SQLite write its temporary files in dir, or where it chooses itself for "".
func tempFolder(ctx context.Context, db *sql.DB, dir string) error {
	if _, err := db.ExecContext(ctx, "PRAGMA temp_store_directory = '"+strings.ReplaceAll(dir, "'", "''")+"'"); err != nil {
		return fmt.Errorf("choose SQLite's temporary folder: %w", err)
	}
	return nil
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
