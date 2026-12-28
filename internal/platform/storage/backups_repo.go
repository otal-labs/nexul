package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var (
	_ backups.Repo  = (*BackupsRepo)(nil)
	_ backups.Files = (*BackupFiles)(nil)
)

// BackupsRepo stores the instance's one backup setting, its secret key sealed, and the backup rows.
type BackupsRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

// Settings returns the zero Settings when the instance has none. A secret key sealed under another auth secret, as
// after a restore onto a new machine, reads as none with backups off, so the Owner can enter it again.
func (r *BackupsRepo) Settings(ctx context.Context) (backups.Settings, error) {
	row, err := r.q.GetBackupSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return backups.Settings{}, nil
	}
	if err != nil {
		return backups.Settings{}, fmt.Errorf("get backup settings: %w", err)
	}
	st := backups.Settings{
		InstanceID: row.InstanceID, Enabled: row.Enabled != 0, Endpoint: row.Endpoint, Region: row.Region, Bucket: row.Bucket, Prefix: row.Prefix,
		AccessKeyID: row.AccessKeyID, Keep: int(row.Keep), UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if row.SecretAccessKey == "" {
		return st, nil
	}
	secret, err := crypto.Decrypt(r.encKey, row.SecretAccessKey)
	if err != nil {
		warnLost(ctx, row.SecretAccessKey, "the backup bucket's secret key")
		st.Enabled, st.SecretLost = false, true
		return st, nil
	}
	st.SecretAccessKey = string(secret)
	return st, nil
}

// SetSettings replaces the settings, with its events in the same transaction. A lost secret key that is not entered again
// stays as it is stored, with its switch.
func (r *BackupsRepo) SetSettings(ctx context.Context, s backups.Settings, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.setSettings(ctx, tx, s); err != nil {
			return err
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

func (r *BackupsRepo) setSettings(ctx context.Context, tx *sql.Tx, s backups.Settings) error {
	q := r.q.WithTx(tx)
	sealed, enabled := "", boolToInt(s.Enabled)
	if s.SecretLost {
		row, err := q.GetBackupSettings(ctx)
		if err != nil {
			return fmt.Errorf("get backup settings: %w", err)
		}
		sealed, enabled = row.SecretAccessKey, row.Enabled
	}
	if s.SecretAccessKey != "" {
		var err error
		if sealed, err = crypto.Encrypt(r.encKey, []byte(s.SecretAccessKey)); err != nil {
			return fmt.Errorf("encrypt backup secret access key: %w", err)
		}
		enabled = boolToInt(s.Enabled)
	}
	err := q.SetBackupSettings(ctx, sqlcgen.SetBackupSettingsParams{
		InstanceID: s.InstanceID, Enabled: enabled, Endpoint: s.Endpoint, Region: s.Region, Bucket: s.Bucket, Prefix: s.Prefix,
		AccessKeyID: s.AccessKeyID, SecretAccessKey: sealed, Keep: int64(s.Kept()), UpdatedBy: s.UpdatedBy, UpdatedAt: s.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("set backup settings: %w", err)
	}
	return nil
}

// Proposal returns the change waiting for a person, nil when none does.
func (r *BackupsRepo) Proposal(ctx context.Context) (*backups.Proposal, error) {
	row, err := r.q.GetBackupProposal(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get backup proposal: %w", err)
	}
	p := &backups.Proposal{
		ID: row.ProposalID, ProposedBy: row.ProposedBy, TokenID: row.TokenID, TokenName: row.TokenName, ProposedAt: time.Unix(row.ProposedAt, 0).UTC(),
	}
	if err := json.Unmarshal([]byte(row.Changes), &p.Changes); err != nil {
		return nil, fmt.Errorf("read backup proposal %s: %w", row.ProposalID, err)
	}
	return p, nil
}

// Propose replaces the change waiting for a person, with its events in the same transaction.
func (r *BackupsRepo) Propose(ctx context.Context, p backups.Proposal, evts ...eventbus.OutboxEvent) error {
	changes, err := json.Marshal(p.Changes)
	if err != nil {
		return fmt.Errorf("encode backup proposal: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetBackupProposal(ctx, sqlcgen.SetBackupProposalParams{
			ProposalID: p.ID, Changes: string(changes), ProposedBy: p.ProposedBy, TokenID: p.TokenID, TokenName: p.TokenName, ProposedAt: p.ProposedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("set backup proposal: %w", err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Approve stores s and drops the proposal, with its events in the same transaction.
func (r *BackupsRepo) Approve(ctx context.Context, s backups.Settings, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.setSettings(ctx, tx, s); err != nil {
			return err
		}
		return r.dropProposal(ctx, tx, evts)
	})
}

// Dismiss drops the proposal, with its events in the same transaction.
func (r *BackupsRepo) Dismiss(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error { return r.dropProposal(ctx, tx, evts) })
}

func (r *BackupsRepo) dropProposal(ctx context.Context, tx *sql.Tx, evts []eventbus.OutboxEvent) error {
	if err := r.q.WithTx(tx).DeleteBackupProposal(ctx); err != nil {
		return fmt.Errorf("delete backup proposal: %w", err)
	}
	return enqueueWorkspaceOutbox(ctx, tx, evts)
}

// Forget deletes the settings and every row, with its events in the same transaction.
func (r *BackupsRepo) Forget(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.DeleteBackupSettings(ctx); err != nil {
			return fmt.Errorf("delete backup settings: %w", err)
		}
		if err := q.DeleteAllBackups(ctx); err != nil {
			return fmt.Errorf("delete backups: %w", err)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Emit writes events that belong to no row.
func (r *BackupsRepo) Emit(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Insert adds a backup row; a name already taken is ErrConflict.
func (r *BackupsRepo) Insert(ctx context.Context, b backups.Backup, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).InsertBackup(ctx, sqlcgen.InsertBackupParams{
			ID: b.ID, Name: b.Name, Status: string(b.Status), Origin: string(b.Origin), StartedBy: b.StartedBy,
			SizeBytes: b.SizeBytes, Sha256: b.SHA256, SchemaVersion: b.SchemaVersion, AppVersion: b.AppVersion, Error: b.Error,
			StartedAt: b.StartedAt.Unix(), FinishedAt: unixOrZero(b.FinishedAt), VerifiedAt: unixOrZero(b.VerifiedAt),
		})
		if err != nil {
			return fmt.Errorf("insert backup %s: %w", b.Name, classifyWriteErr(err))
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Update writes how a backup stands now; a row already gone is ErrNotFound.
func (r *BackupsRepo) Update(ctx context.Context, b backups.Backup, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).UpdateBackup(ctx, sqlcgen.UpdateBackupParams{
			Status: string(b.Status), SizeBytes: b.SizeBytes, Sha256: b.SHA256, SchemaVersion: b.SchemaVersion, Error: b.Error,
			FinishedAt: unixOrZero(b.FinishedAt), VerifiedAt: unixOrZero(b.VerifiedAt), ID: b.ID,
		})
		if err != nil {
			return fmt.Errorf("update backup %s: %w", b.Name, err)
		}
		if n == 0 {
			return fmt.Errorf("update backup %s: %w", b.Name, notFoundIfNoRows(sql.ErrNoRows))
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Get returns one backup row.
func (r *BackupsRepo) Get(ctx context.Context, id string) (backups.Backup, error) {
	row, err := r.q.GetBackup(ctx, id)
	if err != nil {
		return backups.Backup{}, fmt.Errorf("get backup %s: %w", id, notFoundIfNoRows(err))
	}
	return toBackup(row), nil
}

// Page returns the window's rows, newest first, and how many there are.
func (r *BackupsRepo) Page(ctx context.Context, w paging.Window) ([]backups.Backup, int, error) {
	total, err := r.q.CountBackups(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count backups: %w", err)
	}
	rows, err := r.q.ListBackups(ctx, sqlcgen.ListBackupsParams{Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("list backups: %w", err)
	}
	return toBackups(rows), int(total), nil
}

// All returns every row, newest first; retention keeps them few.
func (r *BackupsRepo) All(ctx context.Context) ([]backups.Backup, error) {
	rows, err := r.q.ListAllBackups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	return toBackups(rows), nil
}

// StartedBetween reports whether a backup this instance made started from since until until, both included.
func (r *BackupsRepo) StartedBetween(ctx context.Context, since, until time.Time) (bool, error) {
	n, err := r.q.CountBackupsStartedBetween(ctx, sqlcgen.CountBackupsStartedBetweenParams{Since: since.Unix(), Until: until.Unix()})
	if err != nil {
		return false, fmt.Errorf("count backups since %s: %w", since.Format(time.RFC3339), err)
	}
	return n > 0, nil
}

// Delete removes one row; one already gone is not an error.
func (r *BackupsRepo) Delete(ctx context.Context, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteBackup(ctx, id); err != nil {
			return fmt.Errorf("delete backup %s: %w", id, err)
		}
		return nil
	})
}

func toBackups(rows []sqlcgen.Backup) []backups.Backup {
	out := make([]backups.Backup, len(rows))
	for i, row := range rows {
		out[i] = toBackup(row)
	}
	return out
}

func toBackup(row sqlcgen.Backup) backups.Backup {
	return backups.Backup{
		ID: row.ID, Name: row.Name, Status: backups.Status(row.Status), Origin: backups.Origin(row.Origin), StartedBy: row.StartedBy,
		SizeBytes: row.SizeBytes, SHA256: row.Sha256, SchemaVersion: row.SchemaVersion, AppVersion: row.AppVersion, Error: row.Error,
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), FinishedAt: optionalTime(row.FinishedAt), VerifiedAt: optionalTime(row.VerifiedAt),
	}
}

// BackupFiles is the database's side of a backup and a restore: the snapshot, a copy's checks, and the staging.
type BackupFiles struct {
	db     *sql.DB
	dbPath string
}

// BackupFiles works on the database this store holds, which lives at dbPath.
func (s *Store) BackupFiles(dbPath string) *BackupFiles {
	return &BackupFiles{db: s.db, dbPath: dbPath}
}

// Snapshot writes a consistent copy of the live database to a scratch file beside the snapshots, and checks it.
func (f *BackupFiles) Snapshot(ctx context.Context) (backups.Copy, error) {
	dir := filepath.Join(filepath.Dir(f.dbPath), "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return backups.Copy{}, fmt.Errorf("create backup dir: %w", err)
	}
	path := filepath.Join(dir, snapshotCopy)
	if err := os.RemoveAll(path); err != nil {
		return backups.Copy{}, fmt.Errorf("clear stale snapshot: %w", err)
	}
	// VACUUM INTO reads one consistent view while writers go on, and refuses a path that already exists.
	if _, err := f.db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		// A copy cut short by a full disk or a stop must not stay on the database's own disk until the next night.
		f.Discard(path)
		return backups.Copy{}, fmt.Errorf("vacuum into %s: %w", path, err)
	}
	cp, err := CheckCopy(ctx, path)
	if err != nil {
		f.Discard(path)
		return backups.Copy{}, err
	}
	return cp, nil
}

// DownloadPath is the scratch file a copy fetched for a restore is written to.
func (f *BackupFiles) DownloadPath() string {
	return RestoreDownloadPath(f.dbPath)
}

// Check opens the copy at path and runs its checks.
func (f *BackupFiles) Check(ctx context.Context, path string) (backups.Copy, error) {
	return CheckCopy(ctx, path)
}

// Stage puts the checked copy at path where the next start swaps it in.
func (f *BackupFiles) Stage(ctx context.Context, path string, req backups.RestoreRequest) error {
	return StageRestore(ctx, f.dbPath, path, req)
}

// Discard removes a scratch file; one already gone is not an error.
func (f *BackupFiles) Discard(path string) {
	// best-effort: the next snapshot or download clears a leftover. SQLite's journal or log of a copy cut short sits beside it.
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		_ = os.Remove(path + suffix) //nolint:errcheck // best-effort: the next snapshot or download clears a leftover
	}
}

// Sweep removes the scratch files a server that was stopped mid-backup or mid-restore left: each is as large as the
// database. A staged restore is not scratch and stays, and so does the copy a restore command is making right now.
func (f *BackupFiles) Sweep() {
	f.Discard(filepath.Join(filepath.Dir(f.dbPath), "backups", snapshotCopy))
	atOnce, cancel := context.WithCancel(context.Background())
	cancel()
	lock, err := lockRestoreDir(atOnce, f.dbPath, "a starting server")
	if err != nil {
		return
	}
	f.Discard(f.DownloadPath())
	_ = lock.Release() //nolint:errcheck // closing a file nothing was written to
}
