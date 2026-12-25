package storage

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// bulkMove is a migration that writes much of what the database holds a second time (ADR 0581).
type bulkMove struct {
	what string
	// bytes is the query for how much, on the schema before the migration.
	bytes string
}

// pagesHolding is the SQL for what rows of length bytes take on disk. Two rows of more than half a page share none, so
// many small files take up to twice their bytes; 4092 is what a page of a longer one holds.
func pagesHolding(length string) string {
	return "COALESCE(SUM((" + length + " / 4092 + 1) * 4096), 0)"
}

var bulkMoves = map[string]bulkMove{
	"0553_user_pictures":         {what: "profile pictures", bytes: `SELECT ` + pagesHolding(`octet_length(avatar_override_url)`) + ` FROM users`},
	"0554_attachments_data_last": {what: "uploaded files", bytes: `SELECT ` + pagesHolding(`length(data)`) + ` FROM attachments`},
	// The index of a text takes about as much as the text.
	"0602_search_cjk": {what: "Chinese, Japanese and Korean text", bytes: `SELECT
		(SELECT COALESCE(SUM(octet_length(title) + octet_length(body)), 0) FROM tickets WHERE has_cjk(title) OR has_cjk(body)) +
		(SELECT COALESCE(SUM(octet_length(title) + octet_length(body_md)), 0) FROM docs WHERE has_cjk(title) OR has_cjk(body_md))`},
}

const (
	// bulkSpare is what a start leaves for its other migrations beside the ones that move much.
	bulkSpare = 64 << 20
	// bulkSlow is from how many bytes on a move is announced as taking longer than the others.
	bulkSlow = 64 << 20
)

// moving is how many bytes of pages version writes again, 0 for a migration that is no bulk move.
func moving(db *sql.DB, version string) (n int64, err error) {
	move, ok := bulkMoves[version]
	if !ok {
		return 0, nil
	}
	if err := db.QueryRow(move.bytes).Scan(&n); err != nil {
		return 0, fmt.Errorf("measure the %s that %s moves: %w", move.what, version, err)
	}
	return n, nil
}

// checkBulkRoom refuses pending migrations the disk has no room for, before any of them runs: running out halfway would
// leave the database between two releases. A move is written to the log and folded into the file from there, while the
// old copy still holds its pages, so it takes its bytes twice. snapshot is what else the start is about to write there.
func checkBulkRoom(db *sql.DB, pending []string, snapshot int64, free func(string) (int64, error)) error {
	all, err := embeddedVersions()
	if err != nil {
		return err
	}
	if len(pending) == len(all) {
		return nil // an empty database, without even the tables that are asked
	}
	var total int64
	var what string
	for _, version := range pending {
		n, err := moving(db, version)
		if err != nil {
			return err
		}
		if n > 0 {
			total += n
			what = joinWords(what, bulkMoves[version].what)
		}
	}
	if total == 0 {
		return nil
	}
	path, err := databasePath(db)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	need := 2*total + snapshot + bulkSpare
	has, err := free(dir)
	if err != nil || has == 0 {
		// Some mounts can't say, or say none. A disk that is full after all fails the snapshot, before any migration.
		slog.Warn("the free disk could not be checked before moving much of the database", "folder", dir, "takes_mb", mb(need), "error", err)
		return nil
	}
	if has < need {
		with := ""
		if snapshot > 0 {
			with = ", with the copy made first"
		}
		return fmt.Errorf("the disk is too full to update the database: moving its %d MB of %s takes %d MB free in %s%s, and %d MB is free",
			mb(total), what, mb(need), dir, with, has>>20)
	}
	return nil
}

func joinWords(before, next string) string {
	if before == "" {
		return next
	}
	return before + " and " + next
}

// mb rounds up, so a small need never reads as none.
func mb(n int64) int64 { return (n + 1<<20 - 1) >> 20 }

// snapshotRoom is what the snapshot before an upgrade takes on the database's own disk.
func snapshotRoom(db *sql.DB, dir string) (int64, error) {
	path, err := databasePath(db)
	if err != nil {
		return 0, err
	}
	if exists(dir) {
		same, err := osfile.SameDisk(filepath.Dir(path), dir)
		if err != nil || !same {
			return 0, err
		}
	}
	held, err := readSpace(context.Background(), db)
	return held.live, err
}

func databasePath(db *sql.DB) (path string, err error) {
	// hand-written: a pragma, which sqlc cannot express
	if err := db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
		return "", fmt.Errorf("find the database's file: %w", err)
	}
	return path, nil
}
