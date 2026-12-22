package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/osfile"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// A restore is staged beside the database as a copy and a marker; the marker is written last and removed last, so
// its presence means a complete, confirmed copy waits (ADR 0229).
const (
	restoreDirName = "restore"
	pendingCopy    = "pending.db"
	pendingMarker  = "pending.json"
	downloadCopy   = "download.db.tmp"
	snapshotCopy   = "snapshot.db.tmp"
)

func restoreDir(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), restoreDirName)
}

// RestoreDownloadPath is the scratch file a copy is fetched or copied to before it is checked and staged.
func RestoreDownloadPath(dbPath string) string {
	return filepath.Join(restoreDir(dbPath), downloadCopy)
}

// CheckCopy opens the database file at path without changing it and runs SQLite's integrity check, then refuses a
// file that is not a Nexul database or whose schema this binary does not know.
func CheckCopy(ctx context.Context, path string) (cp backups.Copy, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return backups.Copy{}, fmt.Errorf("read the copy: %w", err)
	}
	db, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return backups.Copy{}, fmt.Errorf("open the copy: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	var verdict string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&verdict); err != nil {
		return backups.Copy{}, fmt.Errorf("the copy is not a readable SQLite database: %w", err)
	}
	if verdict != "ok" {
		return backups.Copy{}, fmt.Errorf("the copy failed SQLite's integrity check: %s", verdict)
	}
	unknown, newest, err := schemaVersions(db)
	if err != nil || newest == "" {
		return backups.Copy{}, errors.Join(errors.New("the copy is not a Nexul database"), err)
	}
	if unknown != "" {
		return backups.Copy{}, fmt.Errorf("the copy's schema %s is newer than this server; upgrade the server before restoring it", unknown)
	}
	sum, err := sha256File(path)
	if err != nil {
		return backups.Copy{}, err
	}
	return backups.Copy{Path: path, Size: info.Size(), SHA256: sum, SchemaVersion: newest}, nil
}

// readOnlyDSN opens the file at path without changing it: immutable keeps SQLite from writing a -wal or -shm beside
// a file that is only being read. A file URI takes an absolute, slash-separated path; a relative one read as a host.
func readOnlyDSN(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}).String()
}

// PrepareRestore copies src into the restore directory and checks the copy, for a restore from a file.
func PrepareRestore(ctx context.Context, dbPath string, src *BackupFile) (cp backups.Copy, err error) {
	lock, err := lockRestoreDir(ctx, dbPath, "nexul-server restore")
	if err != nil {
		return backups.Copy{}, err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	if err := roomToSetAside(dbPath); err != nil {
		return backups.Copy{}, err
	}
	dst := RestoreDownloadPath(dbPath)
	if err := makeRestoreDir(dbPath); err != nil {
		return backups.Copy{}, err
	}
	if err := src.copyTo(dst); err != nil {
		discardCopy(dst)
		return backups.Copy{}, err
	}
	cp, err = CheckCopy(ctx, dst)
	if err != nil {
		discardCopy(dst)
		return backups.Copy{}, err
	}
	return cp, nil
}

func makeRestoreDir(dbPath string) error {
	if err := os.MkdirAll(restoreDir(dbPath), 0o700); err != nil {
		return fmt.Errorf("create restore dir: %w", err)
	}
	return nil
}

// BackupFile is a database file to restore from, opened with the write-ahead log beside it, if there is one: a database
// set aside before it could be checkpointed has rows only in its log, and the .db alone would lose them.
type BackupFile struct{ db, log *os.File }

// OpenBackup opens the backup at path. The files stay readable when the process gives up root afterwards.
func OpenBackup(path string) (*BackupFile, error) {
	db, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open the backup: %w", err)
	}
	log, err := os.Open(path + "-wal")
	if err != nil && !os.IsNotExist(err) {
		return nil, errors.Join(fmt.Errorf("open the backup's write-ahead log: %w", err), db.Close())
	}
	return &BackupFile{db: db, log: log}, nil
}

// Close closes the backup's files.
func (b *BackupFile) Close() error {
	if b.log == nil {
		return b.db.Close()
	}
	return errors.Join(b.db.Close(), b.log.Close())
}

// roomToSetAside refuses a restore whose swap would have to copy the live database to a disk without room for it. On
// the database's own disk the swap renames it, which takes none.
func roomToSetAside(dbPath string) error {
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	live, err := os.Stat(dbPath)
	if err != nil || !exists(dir) {
		return nil //nolint:nilerr // nothing to set aside, or a folder the swap makes on the database's own disk
	}
	same, err := osfile.SameDisk(filepath.Dir(dbPath), dir)
	if err != nil || same {
		return err
	}
	free, err := osfile.Free(dir)
	if err != nil {
		return fmt.Errorf("read the free space in %s: %w", dir, err)
	}
	if free < live.Size() {
		return fmt.Errorf("a restore keeps the database it replaces in %s, which is on another disk with %d MB free, and the database takes %d MB; nothing was changed",
			dir, free>>20, live.Size()>>20)
	}
	return nil
}

// copyTo copies the backup to dst with whatever its write-ahead log still holds folded in.
func (b *BackupFile) copyTo(dst string) error {
	if err := copyOpen(b.db, dst, 0o600); err != nil {
		return err
	}
	if b.log == nil {
		return nil
	}
	if err := copyOpen(b.log, dst+"-wal", 0o600); err != nil {
		return err
	}
	if err := checkpoint(dst); err != nil {
		return fmt.Errorf("fold the write-ahead log beside %s into the copy: %w", filepath.Base(b.db.Name()), err)
	}
	// Folded in, the log is empty; nothing of it may travel on beside the copy.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(dst + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("clear the folded log: %w", err)
		}
	}
	return nil
}

// discardCopy removes a copy and whatever SQLite left beside it; best-effort, since the caller reports why.
func discardCopy(dst string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(dst + suffix) //nolint:errcheck // a partial copy must not stay on the database's disk
	}
}

// restoreMarker is what a staged restore leaves beside its copy: who asked, when it was staged, and, once the swap
// has begun, the name the live database is set aside under, so a start that resumes a swap finishes the same one.
type restoreMarker struct {
	backups.RestoreRequest
	StagedAt time.Time `json:"staged_at"`
	Began    bool      `json:"began,omitempty"`
	KeptAs   string    `json:"kept_as,omitempty"`
}

// RestoreLifetime is how long a staged restore waits for the restart that applies it. Past it the start drops the
// copy: a restore asked for now must not replace the database at some unrelated restart days later.
const RestoreLifetime = time.Hour

// beforeRestorePrefix names the database a restore replaced. It is outside backupPrefix on purpose: the keep-five
// prune of migration snapshots and the downgrade guard must never see it.
const beforeRestorePrefix = "before-restore-"

// StageRestore moves the checked copy at path, a file in the restore directory, to where the next start swaps it in
// for the live database, and writes the marker that says so. The copy and the directory are flushed first, so a power
// cut after the swap cannot leave a short file at the database's path.
func StageRestore(ctx context.Context, dbPath, path string, req backups.RestoreRequest) (err error) {
	lock, err := lockRestoreDir(ctx, dbPath, "a restore being staged")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	// Its marker is the only record of where the live database went and of what the swap still has to do.
	if err := refuseMidSwap(dbPath); err != nil {
		return err
	}
	if err := errors.Join(roomToSetAside(dbPath), makeRestoreDir(dbPath)); err != nil {
		return err
	}
	dir := restoreDir(dbPath)
	marker := filepath.Join(dir, pendingMarker)
	// An earlier marker must not vouch for the copy that replaces its own.
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear the earlier staged restore: %w", err)
	}
	if !exists(path) {
		return errors.New("the checked copy is gone: the server started meanwhile and cleared it; run the restore again")
	}
	if err := syncFile(path); err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(dir, pendingCopy)); err != nil {
		return fmt.Errorf("stage the copy: %w", err)
	}
	if err := writeMarker(marker, restoreMarker{RestoreRequest: req, StagedAt: time.Now().UTC()}); err != nil {
		return err
	}
	return syncDir(dir)
}

func writeMarker(marker string, m restoreMarker) error {
	body, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode the restore marker: %w", err)
	}
	if err := writeWhole(marker, body); err != nil {
		return fmt.Errorf("write the restore marker: %w", err)
	}
	return nil
}

// readMarker reads the marker of the restore staged for the database at dbPath, nil when there is none.
func readMarker(dbPath string) (*restoreMarker, error) {
	body, err := os.ReadFile(filepath.Join(restoreDir(dbPath), pendingMarker))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the restore marker: %w", err)
	}
	var m restoreMarker
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("parse the restore marker: %w", err)
	}
	return &m, nil
}

// refuseMidSwap is an error while a restore has begun to swap its copy in: only a start may touch the files until then.
func refuseMidSwap(dbPath string) error {
	m, err := readMarker(dbPath)
	if err != nil {
		return err
	}
	if m != nil && m.Began {
		return fmt.Errorf("a restore of %s was stopped halfway; start the server, which finishes it, and then try again", m.Name)
	}
	return nil
}

// ApplyPendingRestore swaps a staged copy in for the database lock holds; call it before the database is opened. It
// returns nil when nothing is staged. A copy that fails its checks, or that waited longer than RestoreLifetime, is
// dropped and the live database kept, which the outcome's Error says; the database a swap replaces is moved into
// backupDir, never deleted. An error means the swap could not finish, or that dbPath holds nothing while a database
// was set aside from it, and the server must not start on whatever is at its path.
func ApplyPendingRestore(ctx context.Context, lock *DatabaseLock, backupDir string) (out *backups.RestoreOutcome, err error) {
	dbPath := lock.dbPath
	staging, err := awaitRestoreDir(ctx, dbPath, "a starting server")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, staging.Release()) }()
	m, err := readMarker(dbPath)
	if err != nil {
		return nil, err
	}
	if m != nil {
		if out, err = applyStaged(ctx, dbPath, backupDir, *m); err != nil {
			return nil, fmt.Errorf("apply the staged restore: %w", err)
		}
	}
	clearUnfinishedMoves(backupDir)
	return out, guardEmpty(dbPath, backupDir)
}

// clearUnfinishedMoves removes what a stop while a database was being copied to another disk left, each up to the
// database's size. The database itself is still where it was.
func clearUnfinishedMoves(dir string) {
	for _, prefix := range []string{beforeRestorePrefix, failedUpgradePrefix} {
		left, err := filepath.Glob(filepath.Join(dir, prefix+"*.tmp"))
		if err != nil {
			slog.Warn("list unfinished copies", "error", err)
		}
		for _, path := range left {
			if err := os.Remove(path); err != nil {
				slog.Warn("remove an unfinished copy", "path", path, "error", err)
			}
		}
	}
}

func applyStaged(ctx context.Context, dbPath, backupDir string, m restoreMarker) (*backups.RestoreOutcome, error) {
	dir := restoreDir(dbPath)
	marker, staged := filepath.Join(dir, pendingMarker), filepath.Join(dir, pendingCopy)
	out := backups.RestoreOutcome{RestoreRequest: m.RestoreRequest, KeptAs: m.KeptAs}
	// A stop between the swap and the marker's removal leaves only the marker; the copy is already live.
	if exists(staged) {
		// A swap that has begun is finished whatever the clock says: its live database is already set aside.
		if !m.Began {
			if out.Error = refuseStaged(ctx, staged, m); out.Error != "" {
				return &out, dropStaged(marker, staged)
			}
		}
		// A database put at the path since the swap was stopped is not the one its aside name holds.
		var err error
		if !m.Began || (exists(dbPath) && !freeFor(dbPath, backupDir, m.KeptAs)) {
			err = beginSwap(marker, dbPath, backupDir, &m)
		}
		out.KeptAs = m.KeptAs
		if err == nil {
			err = setAside(dbPath, backupDir, m.KeptAs)
		}
		if err != nil {
			if !exists(dbPath) {
				return nil, err
			}
			out.KeptAs, out.Error = "", "the database in service could not be set aside, so nothing was restored: "+err.Error()
			return &out, dropStaged(marker, staged)
		}
		if err := swapIn(staged, dbPath); err != nil {
			return nil, err
		}
	}
	if !exists(dbPath) {
		return nil, fmt.Errorf("a restore of %s is staged, but its copy and the database are both missing from %s", out.Name, filepath.Dir(dbPath))
	}
	// An interrupted upgrade's marker names the set-aside database's snapshot, which the next start would take for this one's.
	if err := clearUpgradeMarker(backupDir); err != nil {
		return nil, err
	}
	if err := disown(ctx, dbPath); err != nil {
		return nil, err
	}
	return &out, removeMarker(marker)
}

// dropStaged gives up a staged copy. The marker goes first: one left without its copy reads as a finished swap.
func dropStaged(marker, staged string) error {
	if err := removeMarker(marker); err != nil {
		return err
	}
	if err := os.Remove(staged); err != nil {
		slog.Warn("remove the refused copy", "path", staged, "error", err)
	}
	return nil
}

// swapIn moves the staged copy to the database's path, whose database is already set aside.
func swapIn(staged, dbPath string) error {
	if err := moveFile(staged, dbPath); err != nil {
		return fmt.Errorf("swap the restored database in: %w", err)
	}
	return syncDir(filepath.Dir(dbPath))
}

// keepTrials ends every DNS trial still open as kept, each with its audit row, as every trial's end has.
func keepTrials(ctx context.Context, q *sqlcgen.Queries, at time.Time) error {
	kept, err := q.KeepOpenTrials(ctx, at.Unix())
	if err != nil {
		return err
	}
	for _, id := range kept {
		row := sqlcgen.AppendAuditParams{ID: ids.New(), ActorType: "system", Action: "dns trial kept by a restore " + id, CreatedAt: at.Unix()}
		if err := appendAudit(ctx, q, row, false); err != nil {
			return fmt.Errorf("audit trial %s kept: %w", id, err)
		}
	}
	return nil
}

// disown makes the restored database an instance of its own before any server opens it. The copy carries its source's
// id, its backup rows and the DNS changes that were on trial when it was taken, and the source may still be running, as
// in a restore drill on a second machine. So it gets a new instance id and every backup row is found, or the two would
// write the same object names and each prune the other's backups; and every change still on trial is kept, or the first
// pass here would undo, at the provider, what someone has kept since. It runs before the marker is cleared, so a start
// stopped here does it again.
func disown(ctx context.Context, dbPath string) (err error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("open the restored database: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	// A copy from before backups or trials existed has none to disown.
	var hasBackups, hasTrials bool
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FILTER (WHERE name IN ('backup_settings', 'backups')) = 2, COUNT(*) FILTER (WHERE name = 'dns_trials') = 1
		FROM sqlite_master WHERE type = 'table'`).Scan(&hasBackups, &hasTrials); err != nil {
		return fmt.Errorf("read the restored database: %w", err)
	}
	id, err := backups.NewInstanceID()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("disown the restored database: %w", err)
	}
	q := sqlcgen.New(tx)
	if hasBackups {
		err = errors.Join(q.SetBackupInstanceID(ctx, id), q.MarkBackupsFound(ctx))
	}
	if hasTrials {
		err = errors.Join(err, keepTrials(ctx, q, time.Now()))
	}
	if err != nil {
		return errors.Join(fmt.Errorf("disown the restored database: %w", err), tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("disown the restored database: %w", err)
	}
	return nil
}

// beginSwap records, flushed to disk before the database moves, that the swap has begun and the name the live
// database is set aside under.
func beginSwap(marker, dbPath, backupDir string, m *restoreMarker) error {
	m.Began, m.KeptAs = true, asideName(dbPath, backupDir)
	if err := writeMarker(marker, *m); err != nil {
		return err
	}
	return syncDir(filepath.Dir(marker))
}

// refuseStaged says why a staged copy must not replace the live database, empty when it may.
func refuseStaged(ctx context.Context, staged string, m restoreMarker) string {
	// A marker dated ahead of the clock was staged under another clock, and its real age is unknown.
	if age := time.Since(m.StagedAt); m.StagedAt.IsZero() || age > RestoreLifetime || age < -time.Minute {
		return "the staged copy waited more than an hour for the restart that applies it, so it was dropped; ask for the restore again"
	}
	cp, err := CheckCopy(ctx, staged)
	if err != nil {
		return err.Error()
	}
	if cp.SHA256 != m.SHA256 {
		return "the staged copy changed after it was checked"
	}
	return ""
}

// asideName is the name the live database will be set aside under, empty when dbPath holds none.
func asideName(dbPath, backupDir string) string {
	if !exists(dbPath) && !exists(dbPath+"-wal") && !exists(dbPath+"-shm") {
		return ""
	}
	return freeName(backupDir, beforeRestorePrefix)
}

// setAside moves the live database, and whatever of its write-ahead log is left, into backupDir under name. The log
// is folded into the database first; one that cannot be travels beside it under the same name. Whatever a stopped
// start already moved is skipped, so no log of the old database is ever left beside the new one.
func setAside(dbPath, backupDir, name string) error {
	if name == "" {
		return nil
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	if exists(dbPath) {
		if err := checkpoint(dbPath); err != nil {
			// A database too damaged to checkpoint is exactly what a restore replaces, so the swap goes on.
			slog.Warn("fold the write-ahead log before setting the database aside", "error", err)
		}
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if !exists(dbPath + suffix) {
			continue
		}
		if err := moveFile(dbPath+suffix, freeBeside(dbPath+suffix, filepath.Join(backupDir, name+suffix))); err != nil {
			return fmt.Errorf("set the database aside: %w", err)
		}
	}
	return syncDir(backupDir)
}

// freeFor reports whether the database at dbPath can be set aside as name: nothing is there yet, or its own copy is.
func freeFor(dbPath, backupDir, name string) bool {
	path := filepath.Join(backupDir, name)
	return name != "" && (!exists(path) || sameContent(dbPath, path))
}

// freeBeside is path, or path with the first number that is free when another file than src's own copy is there. A log
// may have grown since a stop left its copy, when another program still has the database open; both are kept.
func freeBeside(src, path string) string {
	free := path
	for n := 1; exists(free) && !sameContent(src, free); n++ {
		free = fmt.Sprintf("%s.%d", path, n)
	}
	return free
}

func sameContent(a, b string) bool {
	x, xerr := sha256File(a)
	y, yerr := sha256File(b)
	return xerr == nil && yerr == nil && x == y
}

// moveFile renames src to dst, never over another file. Between two disks, as when the backups folder is a link to
// another one, it copies src and removes it only once the copy is whole and flushed under its final name. A stop
// between those two leaves both, and only the removal is left to do.
func moveFile(src, dst string) error {
	if exists(dst) && sameContent(src, dst) {
		return os.Remove(src)
	}
	err := osfile.Rename(src, dst)
	if !osfile.CrossesDisks(err) {
		return err
	}
	tmp := dst + ".tmp"
	if err := copyLike(src, tmp, src); err != nil {
		_ = os.Remove(tmp) //nolint:errcheck // a partial copy; src is untouched
		return err
	}
	if err := osfile.Rename(tmp, dst); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(dst)); err != nil {
		return err
	}
	return os.Remove(src)
}

func checkpoint(dbPath string) (err error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	_, err = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

func removeMarker(marker string) error {
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear the restore marker: %w", err)
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sha256File(path string) (sum string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read the copy: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash the copy: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dst string) error { return copyMode(src, dst, 0o600) }

// copyLike copies src to dst, which gets the mode of the file it is going to stand for.
func copyLike(src, dst, like string) error {
	info, err := os.Stat(like)
	if err != nil {
		return err
	}
	return copyMode(src, dst, info.Mode().Perm())
}

func copyMode(src, dst string, mode os.FileMode) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	return copyOpen(in, dst, mode)
}

func copyOpen(in *os.File, dst string, mode os.FileMode) error {
	out, err := createNew(dst)
	if err != nil {
		return fmt.Errorf("create the copy: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		return errors.Join(fmt.Errorf("copy %s: %w", in.Name(), err), out.Close())
	}
	if err := out.Chmod(mode); err != nil {
		return errors.Join(fmt.Errorf("set the copy's mode: %w", err), out.Close())
	}
	if err := out.Sync(); err != nil {
		return errors.Join(fmt.Errorf("flush the copy: %w", err), out.Close())
	}
	return out.Close()
}

// syncFile flushes the file at path to disk.
func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open %s to flush it: %w", filepath.Base(path), err)
	}
	if err := f.Sync(); err != nil {
		return errors.Join(fmt.Errorf("flush %s: %w", filepath.Base(path), err), f.Close())
	}
	return f.Close()
}

// syncDir flushes a directory, so a rename inside it survives a power cut; Windows has no such call.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open %s to flush it: %w", filepath.Base(dir), err)
	}
	if err := d.Sync(); err != nil {
		return errors.Join(fmt.Errorf("flush %s: %w", filepath.Base(dir), err), d.Close())
	}
	return d.Close()
}

// writeWhole writes body to path so that a stop leaves the old file or the new one, never part of either.
func writeWhole(path string, body []byte) error {
	tmp := path + ".tmp"
	if err := writeFileSynced(tmp, body); err != nil {
		_ = os.Remove(tmp) //nolint:errcheck // part of a file nothing reads
		return err
	}
	return os.Rename(tmp, path)
}

// createNew makes a new, empty file at path in place of a leftover, never opening what is already there.
func createNew(path string) (*os.File, error) {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
}

func writeFileSynced(path string, body []byte) error {
	f, err := createNew(path)
	if err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if _, err := f.Write(body); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", filepath.Base(path), err), f.Close())
	}
	if err := f.Sync(); err != nil {
		return errors.Join(fmt.Errorf("flush %s: %w", filepath.Base(path), err), f.Close())
	}
	return f.Close()
}
