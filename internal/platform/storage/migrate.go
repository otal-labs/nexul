package storage

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// goSteps run in a migration's own transaction right after its script, for work SQL can't express. A step uses its
// own SQL, frozen to its migration's schema: the generated queries match the newest schema, which an upgrade has not reached.
var goSteps = map[string]func(ctx context.Context, tx *sql.Tx) error{
	"0142_version_change_size":         backfillVersionSizes,
	"0144_memory_history":              backfillMemoryHistory,
	"0157_starting_templates_one_flow": versionRewrittenBuiltinPlays,
	"0158_default_memories":            seedDefaultMemories,
	"0159_seeded_flow_auto_plays":      versionRewrittenBuiltinPlays,
	"0160_trail_memory_reads":          backfillTrailMemoryReads,
	"0170_doc_snippets":                backfillDocSnippets,
	"0192_test_with_ai_evidence":       versionRewrittenBuiltinPlays,
}

// Migrate applies every pending migration. Test helpers use this no-backup path directly; production boots
// through MigrateWithBackup instead.
func Migrate(db *sql.DB) error {
	if err := ensureMigrationsTable(db); err != nil {
		return err
	}
	pending, err := Pending(db)
	if err != nil {
		return err
	}
	return applyPending(db, pending, false, func(int, int, string) {})
}

// MigrateWithBackup refuses to run against a schema newer than this binary (see checkNotNewer), then — only when
// a migration is actually pending — snapshots db into dir before applying anything, keeping the newest 5
// snapshots, and returns how many it applied. An upgrade cut short is finished from the snapshot it already took.
// progress, when set, hears (0, pending) before the snapshot, the count applied after each migration, and before one that
// takes longer than the others what it moves.
func MigrateWithBackup(db *sql.DB, dir, version string, progress func(done, total int, moves string)) (int, error) {
	return migrateWithBackup(db, dir, version, progress, osfile.Free)
}

func migrateWithBackup(db *sql.DB, dir, version string, progress func(done, total int, moves string), free func(string) (int64, error)) (int, error) {
	if err := ensureMigrationsTable(db); err != nil {
		return 0, err
	}
	if err := checkNotNewer(db, dir, version); err != nil {
		return 0, err
	}
	pending, err := Pending(db)
	if err != nil {
		return 0, err
	}
	if len(pending) == 0 {
		// A kill after the last migration's commit leaves the marker, and the next upgrade would go back to this one's
		// snapshot. A folder that can't be written to is no reason to keep a healthy server down.
		if err := clearUpgradeMarker(dir); err != nil {
			slog.Warn("a finished upgrade's marker stays; until it is gone, a later upgrade that fails goes back too far", "error", err)
		}
		return 0, nil
	}
	if progress == nil {
		progress = func(int, int, string) {}
	}
	if err := removeUnfinishedSnapshots(dir); err != nil {
		return 0, err
	}
	if err := checkUpgradeRoom(db, dir, pending, free); err != nil {
		return 0, err
	}
	progress(0, len(pending), "")
	snapshot, err := snapshotBeforeUpgrade(db, dir, version)
	if err != nil {
		return 0, err
	}
	rehearsed, err := takeRehearsalNote(db, dir, version, len(pending))
	if err != nil {
		return 0, err
	}
	if err := applyPending(db, pending, rehearsed, progress); err != nil {
		return 0, fmt.Errorf("%w; the database as it was before the upgrade is %s: restore it and run the release you ran before", err, snapshot)
	}
	return len(pending), clearUpgradeMarker(dir)
}

// removeUnfinishedSnapshots clears what starts killed mid-snapshot left: each is as large as the database, under a stamp
// nothing else prunes, and would count as disk the next start doesn't have.
func removeUnfinishedSnapshots(dir string) error {
	unfinished, err := filepath.Glob(filepath.Join(dir, backupPrefix+"*.db.tmp"))
	if err != nil {
		return fmt.Errorf("list unfinished snapshots: %w", err)
	}
	for _, path := range unfinished {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove an unfinished snapshot: %w", err)
		}
	}
	return nil
}

// checkUpgradeRoom is checkBulkRoom for a start, with what to do about it: the release from before still opens a database
// no migration has touched, and one an earlier start got halfway only goes on.
func checkUpgradeRoom(db *sql.DB, dir string, pending []string, free func(string) (int64, error)) error {
	applied, err := appliedCount(db)
	if err != nil {
		return err
	}
	if interruptedUpgradeSnapshot(dir, applied) != "" {
		if err := checkBulkRoom(db, pending, 0, free); err != nil {
			return fmt.Errorf("%w. An earlier start got part of the way; free some space and start the server again to finish", err)
		}
		return nil
	}
	snapshot, err := snapshotRoom(db, dir)
	if err != nil {
		return err
	}
	if err := checkBulkRoom(db, pending, snapshot, free); err != nil {
		return fmt.Errorf("%w. Nothing was changed: free some space and start the server again, or run the release you ran before", err)
	}
	return nil
}

// upgradeMarker names the snapshot an upgrade started from and how many migrations it held, until the upgrade ends.
const upgradeMarker = "upgrade-in-progress"

// clearUpgradeMarker removes the marker if there is one: on a read-only folder even removing nothing is refused.
func clearUpgradeMarker(dir string) error {
	marker := filepath.Join(dir, upgradeMarker)
	if !exists(marker) {
		return nil
	}
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear the upgrade marker: %w", err)
	}
	return nil
}

// snapshotBeforeUpgrade returns the snapshot to go back to. A start that finishes an upgrade a kill or a failed
// migration cut short keeps the first one: a second would hold a database no release can open, and name itself newest.
func snapshotBeforeUpgrade(db *sql.DB, dir, version string) (string, error) {
	applied, err := appliedCount(db)
	if err != nil {
		return "", err
	}
	if started := interruptedUpgradeSnapshot(dir, applied); started != "" {
		return started, nil
	}
	snapshot, err := Backup(db, dir, version)
	if err != nil {
		return "", fmt.Errorf("backup before migrate: %w", err)
	}
	if err := PruneBackups(dir, 5, filepath.Base(snapshot)); err != nil {
		return "", fmt.Errorf("prune backups: %w", err)
	}
	marker := fmt.Sprintf("%s\n%d\n", filepath.Base(snapshot), applied)
	if err := osfile.WriteFile(filepath.Join(dir, upgradeMarker), []byte(marker), 0o600); err != nil {
		return "", fmt.Errorf("write the upgrade marker: %w", err)
	}
	return snapshot, syncDir(dir)
}

func appliedCount(db *sql.DB) (n int, err error) {
	// hand-written: schema_migrations is created outside the migrations sqlc reads, so it has no generated query
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count applied migrations: %w", err)
	}
	return n, nil
}

// interruptedUpgradeSnapshot is the snapshot of an upgrade still under way, or "" when there is none: the marker's
// snapshot is on disk and the database is past it. A database level with it was restored and has run since.
func interruptedUpgradeSnapshot(dir string, applied int) string {
	raw, err := os.ReadFile(filepath.Join(dir, upgradeMarker))
	if err != nil {
		return ""
	}
	var name string
	var held int
	if _, err := fmt.Sscanf(string(raw), "%s\n%d", &name, &held); err != nil || applied <= held {
		return ""
	}
	snapshot := filepath.Join(dir, filepath.Base(name))
	if _, err := os.Stat(snapshot); err != nil {
		return ""
	}
	return snapshot
}

// Pending returns the embedded migration versions not yet recorded in schema_migrations, in apply order.
func Pending(db *sql.DB) ([]string, error) {
	if err := ensureMigrationsTable(db); err != nil {
		return nil, err
	}
	versions, err := embeddedVersions()
	if err != nil {
		return nil, err
	}
	var pending []string
	for _, version := range versions {
		applied, err := migrationApplied(db, version)
		if err != nil {
			return nil, err
		}
		if !applied {
			pending = append(pending, version)
		}
	}
	return pending, nil
}

// applyPending checks every reference before each migration commits, so one that breaks a row never lands. rehearsed is
// whether a copy of this database came through that, which leaves this one the checks referencesCheck takes.
func applyPending(db *sql.DB, pending []string, rehearsed bool, progress func(done, total int, moves string)) error {
	for i, version := range pending {
		script, err := migrationFS.ReadFile("migrations/" + version + ".sql")
		if err != nil {
			return fmt.Errorf("read migration %s: %w", version, err)
		}
		bytes, err := moving(db, version)
		if err != nil {
			return err
		}
		if bytes >= bulkSlow {
			moves := fmt.Sprintf("%d MB of %s", mb(bytes), bulkMoves[version].what)
			slog.Info("a migration moves much of the database and takes longer than the others", "migration", version, "moves", moves)
			progress(i, len(pending), moves)
		}
		at := time.Now()
		check := checkForeignKeys
		if rehearsed {
			check = referencesCheck(pending, i)
		}
		if err := applyScript(db, version, string(script), check); err != nil {
			return fmt.Errorf("apply migration %s: %w", version, err)
		}
		if bytes >= bulkSlow {
			slog.Info("the migration is done", "migration", version, "took", time.Since(at).Round(time.Millisecond).String())
		}
		progress(i+1, len(pending), "")
	}
	return nil
}

// checkNotNewer refuses to proceed when schema_migrations names a version this binary's embedded set does not
// know: an older binary against a newer database, guarded rather than let loose on a schema it can't understand.
func checkNotNewer(db *sql.DB, backupDir, binaryVersion string) error {
	unknown, _, err := schemaVersions(db)
	if err != nil {
		return err
	}
	if unknown != "" {
		return newerSchemaError(unknown, backupDir, binaryVersion)
	}
	return nil
}

// CheckSchema refuses a database whose schema is not this binary's own, for a command that reads and writes it beside the
// server and migrates nothing.
func CheckSchema(db *sql.DB, dbPath, binaryVersion string) error {
	if err := checkNotNewer(db, filepath.Join(filepath.Dir(dbPath), "backups"), binaryVersion); err != nil {
		return err
	}
	pending, err := Pending(db)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return fmt.Errorf("the database is from an earlier release; start the server once, which brings it up to %s", binaryVersion)
	}
	return nil
}

// schemaVersions reads schema_migrations: the first version this binary's embedded set does not know, empty when it
// knows them all, and the newest version recorded.
func schemaVersions(db *sql.DB) (unknown, newest string, err error) {
	versions, err := embeddedVersions()
	if err != nil {
		return "", "", err
	}
	known := make(map[string]bool, len(versions))
	for _, v := range versions {
		known[v] = true
	}

	rows, err := db.Query(`SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return "", "", fmt.Errorf("read schema_migrations: %w", err)
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()

	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return "", "", fmt.Errorf("scan schema_migrations: %w", err)
		}
		newest = v
		if unknown == "" && !known[v] {
			unknown = v
		}
	}
	return unknown, newest, rows.Err()
}

func newerSchemaError(schemaVersion, backupDir, binaryVersion string) error {
	restore := "the newest snapshot in " + backupDir
	if path := newestBackupPath(backupDir); path != "" {
		restore = path
	}
	return fmt.Errorf("database schema %s is newer than this binary (%s); restore %s or upgrade the binary", schemaVersion, binaryVersion, restore)
}

func ensureMigrationsTable(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version     TEXT PRIMARY KEY,
		applied_at  INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	return nil
}

func embeddedVersions() ([]string, error) {
	files, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(files)
	versions := make([]string, len(files))
	for i, file := range files {
		versions[i] = strings.TrimSuffix(strings.TrimPrefix(file, "migrations/"), ".sql")
	}
	return versions, nil
}

func migrationApplied(db *sql.DB, version string) (bool, error) {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&n); err != nil {
		return false, fmt.Errorf("check migration %s: %w", version, err)
	}
	return n > 0, nil
}

// referencesCheck is the check pending[i] commits under once a rehearsal has checked after each. It reads every reference
// there is, again and again from the disk on a server whose memory can't hold them, so only two migrations take it: the
// first, whose refusal of rows broken before leaves the database as it was, and the last, which answers for all of them
// and stays pending while a row is broken.
func referencesCheck(pending []string, i int) func(*sql.Tx) error {
	if i == 0 || len(pending) == 2 {
		return checkForeignKeys
	}
	if i < len(pending)-1 {
		return func(*sql.Tx) error { return nil }
	}
	return func(tx *sql.Tx) error {
		if err := checkForeignKeys(tx); err != nil {
			return fmt.Errorf("it or one before it, back to the one after %s, left this: %w", pending[0], err)
		}
		return nil
	}
}

func applyScript(db *sql.DB, version, script string, check func(*sql.Tx) error) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("connect for migration %s: %w", version, err)
	}
	defer func() {
		err = errors.Join(err, conn.Close())
	}()
	// SQLite only honours this outside a transaction; left on, rebuilding a table would cascade its DROP.
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("disable foreign keys for migration %s: %w", version, err)
	}
	defer func() {
		if _, ferr := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`); ferr != nil {
			err = errors.Join(err, fmt.Errorf("re-enable foreign keys after migration %s: %w", version, ferr))
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", version, err)
	}
	defer func() {
		// Rollback after a successful Commit is a harmless no-op that returns sql.ErrTxDone.
		if rerr := tx.Rollback(); rerr != nil && !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()

	if _, err := tx.Exec(script); err != nil {
		return fmt.Errorf("exec migration %s: %w", version, err)
	}
	if step, ok := goSteps[version]; ok {
		if err := step(ctx, tx); err != nil {
			return fmt.Errorf("step of migration %s: %w", version, err)
		}
	}
	if err := check(tx); err != nil {
		return fmt.Errorf("migration %s: %w", version, err)
	}
	// hand-written: schema_migrations is created here, outside the migrations sqlc reads, so it has no generated query
	if _, err := tx.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, time.Now().Unix()); err != nil {
		return fmt.Errorf("record migration %s: %w", version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", version, err)
	}
	return nil
}

// checkForeignKeys stands in for the enforcement a migration runs without, refusing a commit that leaves a row
// pointing at nothing.
func checkForeignKeys(tx *sql.Tx) (err error) {
	// hand-written: a pragma, which sqlc cannot express
	rows, err := tx.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("check foreign keys: %w", err)
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()
	if rows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var fkID int
		if err := rows.Scan(&table, &rowID, &parent, &fkID); err != nil {
			return fmt.Errorf("scan foreign key check: %w", err)
		}
		return fmt.Errorf("a row in %s references a missing %s", table, parent)
	}
	return rows.Err()
}
