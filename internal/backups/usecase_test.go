package backups_test

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/backups/testutil"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

const (
	bucketName = "acme-backups"
	folder     = "nexul/prod"
	version    = "v1.2.3"
)

func ptr[T any](v T) *T { return &v }

// gate refuses the actions it lists, as a caller without them is refused.
type gate map[permissions.Action]bool

func (g gate) RequireAnywhere(_ context.Context, a permissions.Action) error {
	if g[a] {
		return apperrs.ErrForbidden
	}
	return nil
}

// instance is one server's database, its backups service and the restarts it asked for.
type instance struct {
	svc      *backups.Service
	db       *sql.DB
	dbPath   string
	restarts atomic.Int32
}

type option func(*backups.Config)

func withGate(g gate) option { return func(c *backups.Config) { c.Gate = g } }

// withClock gives several instances one wall clock the test moves, as machines share the real one.
func withClock(now *atomic.Pointer[time.Time]) option {
	return func(c *backups.Config) { c.Now = func() time.Time { return *now.Load() } }
}

func withFiles(wrap func(backups.Files) backups.Files) option {
	return func(c *backups.Config) { c.Files = wrap(c.Files) }
}

// newInstance opens a migrated database in its own data directory; each reading of its clock is a minute later, so
// every backup gets its own name.
func newInstance(t *testing.T, opts ...option) *instance {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "data", "nexul.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o755))
	migrated.Copy(t, dbPath)
	in := openInstance(t, dbPath, opts...)
	in.start(t)
	return in
}

// openInstance is a server on the database at dbPath that has wired its services and not yet started them.
func openInstance(t *testing.T, dbPath string, opts ...option) *instance {
	t.Helper()
	in := &instance{dbPath: dbPath}
	var err error
	in.db, err = storage.OpenDB(in.dbPath)
	require.NoError(t, err)
	store := storage.New(in.db, []byte("0123456789abcdef0123456789abcdef"))
	var minute atomic.Int64
	cfg := backups.Config{
		Repo: store.Backups, Files: store.BackupFiles(in.dbPath), Gate: gate{}, Version: version,
		Now: func() time.Time {
			return time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC).Add(time.Duration(minute.Add(1)) * time.Minute)
		},
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	in.svc = backups.NewService(cfg)
	t.Cleanup(func() {
		in.svc.Close()
		_ = in.db.Close() //nolint:errcheck // a test that swapped the database already closed it
	})
	return in
}

func (in *instance) start(t *testing.T) {
	t.Helper()
	in.svc.Start(t.Context(), func() { in.restarts.Add(1) })
}

func newBucket(t *testing.T) (*testutil.FakeS3, backups.Patch) {
	t.Helper()
	fake := testutil.NewFakeS3(bucketName)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return fake, backups.Patch{
		Endpoint: ptr(srv.URL), Bucket: ptr(bucketName), Prefix: ptr(folder), AccessKeyID: ptr("AKIAEXAMPLE"), SecretAccessKey: ptr("s3cret"),
	}
}

// backUp takes one backup and returns its row once it finished.
func (in *instance) backUp(t *testing.T) backups.Backup {
	t.Helper()
	started, err := in.svc.RunNow(t.Context())
	require.NoError(t, err)
	require.Equal(t, backups.StatusRunning, started.Status)
	in.svc.Wait()
	for _, b := range in.rows(t) {
		if b.ID == started.ID {
			return b
		}
	}
	require.Fail(t, "the backup's row is gone", started.Name)
	return backups.Backup{}
}

func (in *instance) rows(t *testing.T) []backups.Backup {
	t.Helper()
	rows, _, err := in.svc.Page(t.Context(), paging.Window{})
	require.NoError(t, err)
	return rows
}

func (in *instance) topics(t *testing.T) []string {
	t.Helper()
	rows, err := in.db.QueryContext(t.Context(), `SELECT topic FROM outbox ORDER BY created_at, id`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []string
	for rows.Next() {
		var topic string
		require.NoError(t, rows.Scan(&topic))
		out = append(out, topic)
	}
	require.NoError(t, rows.Err())
	return out
}

func names(rows []backups.Backup) []string {
	out := make([]string, len(rows))
	for i, b := range rows {
		out[i] = b.Name
	}
	return out
}

func staged(in *instance) bool {
	_, err := os.Stat(filepath.Join(filepath.Dir(in.dbPath), "restore", "pending.json"))
	return err == nil
}

// swap stops the instance's database and runs what the next start runs before it opens one.
func (in *instance) swap(t *testing.T) *backups.RestoreOutcome {
	t.Helper()
	require.NoError(t, in.db.Close())
	out, err := storage.ApplyPendingRestore(t.Context(), lockedForStart(t, in.dbPath), filepath.Join(filepath.Dir(in.dbPath), "backups"))
	require.NoError(t, err)
	return out
}

type pair struct {
	Seq  int
	Half string
	Note string
}

func ledger(t *testing.T, db *sql.DB, upTo int) []pair {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT seq, half, note FROM ledger WHERE seq <= ? ORDER BY seq, half`, upTo)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []pair
	for rows.Next() {
		var p pair
		require.NoError(t, rows.Scan(&p.Seq, &p.Half, &p.Note))
		out = append(out, p)
	}
	require.NoError(t, rows.Err())
	return out
}

// writePair commits both halves of one sequence number in one transaction, as a consistent copy must hold them.
func writePair(ctx context.Context, db *sql.DB, seq int) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, half := range []string{"a", "b"} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ledger (seq, half, note) VALUES (?, ?, ?)`, seq, half, fmt.Sprintf("%s of %d %s", half, seq, strings.Repeat("x", 120))); err != nil {
			return errors.Join(err, tx.Rollback())
		}
	}
	return tx.Commit()
}

// The round trip the feature exists for: a backup taken while the database is being written to, restored into an
// empty directory, holds a consistent view: every pair whole, no gap, and the same rows the live database has.
func TestBackup_TakenWhileTheDatabaseIsWritten_RestoresIntoAnEmptyPlaceWithEveryCommittedPair(t *testing.T) {
	// The writer runs only while the snapshot is taken: it writes beside the app's serializer, so left running it could
	// hold the write lock through the backup's own row writes until their busy timeout ran out.
	var during duringSnapshot
	in := newInstance(t, withFiles(func(f backups.Files) backups.Files { return writtenFiles{Files: f, during: &during} }))
	fake, patch := newBucket(t)
	ctx := t.Context()
	_, err := in.db.ExecContext(ctx, `CREATE TABLE ledger (seq INTEGER NOT NULL, half TEXT NOT NULL, note TEXT NOT NULL, PRIMARY KEY (seq, half))`)
	require.NoError(t, err)
	const seeded = 4000
	_, err = in.db.ExecContext(ctx, `INSERT INTO ledger WITH RECURSIVE n(seq) AS (SELECT 1 UNION ALL SELECT seq + 1 FROM n WHERE seq < ?)
		SELECT seq, half, printf('%s of %d %s', half, seq, printf('%.120c', 'x')) FROM n, (SELECT 'a' AS half UNION ALL SELECT 'b')`, seeded)
	require.NoError(t, err)
	_, err = in.svc.Update(onDevice(ctx), patch)
	require.NoError(t, err)

	var written atomic.Int64
	written.Store(seeded)
	var writeErr error
	during.start = func() (stop func()) {
		stopped := make(chan struct{})
		first := make(chan struct{})
		var writer sync.WaitGroup
		writer.Go(func() {
			for seq := seeded + 1; ; seq++ {
				writeErr = writePair(ctx, in.db, seq)
				if writeErr == nil {
					written.Store(int64(seq))
				}
				if seq == seeded+1 {
					close(first)
				}
				if writeErr != nil {
					return
				}
				select {
				case <-stopped:
					return
				default:
				}
			}
		})
		<-first
		return func() { close(stopped); writer.Wait() }
	}
	before := int(written.Load())
	b := in.backUp(t)
	require.NoError(t, writeErr)
	require.Equal(t, backups.StatusCompleted, b.Status, b.Error)
	require.Greater(t, int(written.Load()), before, "the database was written to while the snapshot was taken")
	require.NotNil(t, b.VerifiedAt)

	object := fake.Body(folder + "/" + b.Name)
	require.Len(t, object, int(b.SizeBytes))
	file := filepath.Join(t.TempDir(), b.Name)
	require.NoError(t, os.WriteFile(file, object, 0o600))
	empty := filepath.Join(t.TempDir(), "data", "nexul.db")
	src, err := storage.OpenBackup(file)
	require.NoError(t, err)
	cp, err := storage.PrepareRestore(ctx, empty, src)
	require.NoError(t, src.Close())
	require.NoError(t, err)
	assert.Equal(t, b.SHA256, cp.SHA256, "the object is the copy that was checked")
	require.NoError(t, storage.StageRestore(ctx, empty, cp.Path, backups.RestoreRequest{Name: b.Name, SHA256: cp.SHA256}))
	out, err := storage.ApplyPendingRestore(ctx, lockedForStart(t, empty), filepath.Join(filepath.Dir(empty), "backups"))
	require.NoError(t, err)
	require.NotNil(t, out)
	require.Empty(t, out.Error)
	assert.Empty(t, out.KeptAs, "an empty place had no database to keep")

	restored, err := storage.OpenDB(empty)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, restored.Close()) })
	var top, count int
	require.NoError(t, restored.QueryRowContext(ctx, `SELECT MAX(seq), COUNT(*) FROM ledger`).Scan(&top, &count))
	assert.GreaterOrEqual(t, top, before, "everything committed before the backup started is in it")
	assert.LessOrEqual(t, top, int(written.Load()))
	assert.Equal(t, 2*top, count, "every sequence number up to the newest holds both halves: no torn transaction, no gap")
	assert.Equal(t, ledger(t, in.db, top), ledger(t, restored, top), "the restored rows are the live database's own")
}

// A restore from the page: the copy is staged and the server asked to restart once; the swap at the next start
// brings back the backup's data and keeps the database it replaced.
func TestRestore_WithTheTypedName_SwapsTheBackupInAtTheNextStartAndKeepsTheOldDatabase(t *testing.T) {
	_, patch := newBucket(t)
	in := newInstance(t)
	ctx := t.Context()
	mark := func(db *sql.DB, v string) {
		_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS marks (v TEXT)`)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `INSERT INTO marks (v) VALUES (?)`, v)
		require.NoError(t, err)
	}
	marks := func(db *sql.DB) (out []string) {
		rows, err := db.QueryContext(ctx, `SELECT v FROM marks ORDER BY rowid`)
		require.NoError(t, err)
		defer func() { require.NoError(t, rows.Close()) }()
		for rows.Next() {
			var v string
			require.NoError(t, rows.Scan(&v))
			out = append(out, v)
		}
		require.NoError(t, rows.Err())
		return out
	}
	_, err := in.svc.Update(onDevice(ctx), patch)
	require.NoError(t, err)
	mark(in.db, "before the backup")
	b := in.backUp(t)
	require.Equal(t, backups.StatusCompleted, b.Status, b.Error)
	mark(in.db, "after the backup")

	state, err := in.svc.Restore(ctx, b.ID, b.Name)
	require.NoError(t, err)
	assert.Equal(t, backups.RestorePreparing, state.State)
	in.svc.Wait()
	require.Equal(t, int32(1), in.restarts.Load(), "the server is asked to restart once the copy is staged")
	assert.Equal(t, []string{"before the backup", "after the backup"}, marks(in.db), "nothing live changes before the restart")

	out := in.swap(t)
	require.NotNil(t, out)
	require.Empty(t, out.Error)
	assert.Equal(t, b.Name, out.Name)
	again := openInstance(t, in.dbPath)
	require.NoError(t, again.svc.RecordRestore(ctx, *out))
	again.start(t)
	assert.Equal(t, []string{"before the backup"}, marks(again.db))
	assert.False(t, staged(in), "an applied restore is not applied again")
	v, err := again.svc.View(ctx)
	require.NoError(t, err)
	require.NotNil(t, v.Restore)
	assert.Equal(t, backups.RestoreApplied, v.Restore.State)
	assert.Equal(t, out.KeptAs, v.Restore.KeptAs)
	assert.Contains(t, again.topics(t), backups.TopicRestoreChanged)
	// The copy holds its own row as it stood mid-run; the start closes it as the checked backup it is.
	require.Equal(t, []string{b.Name}, names(again.rows(t)))
	assert.Equal(t, backups.StatusCompleted, again.rows(t)[0].Status)
	assert.NotNil(t, again.rows(t)[0].VerifiedAt)

	kept, err := storage.OpenDB(filepath.Join(filepath.Dir(in.dbPath), "backups", out.KeptAs))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, kept.Close()) })
	assert.Equal(t, []string{"before the backup", "after the backup"}, marks(kept), "the replaced database is the way back")
}

func TestRestore_Refused_StagesNothingAndNeverRestarts(t *testing.T) {
	tests := []struct {
		name    string
		gate    gate
		confirm func(backups.Backup) string
		tamper  bool
		wantErr error
		wantMsg string
	}{
		{name: "without the backup's name", confirm: func(backups.Backup) string { return "yes" }, wantErr: apperrs.ErrInvalid, wantMsg: "confirm must repeat the backup's name"},
		{name: "by someone without instance:restore", gate: gate{permissions.InstanceRestore: true}, confirm: func(b backups.Backup) string { return b.Name }, wantErr: apperrs.ErrForbidden},
		{name: "a copy changed in the bucket", confirm: func(b backups.Backup) string { return b.Name }, tamper: true, wantMsg: "checksum differs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake, patch := newBucket(t)
			in := newInstance(t, withGate(tt.gate))
			ctx := t.Context()
			_, err := in.svc.Update(onDevice(ctx), patch)
			require.NoError(t, err)
			b := in.backUp(t)
			require.Equal(t, backups.StatusCompleted, b.Status, b.Error)
			if tt.tamper {
				// Still a sound database, so only the checksum can tell it is not the copy that was made.
				other, elsewhere := newInstance(t), patch
				elsewhere.Prefix = ptr("other")
				_, err := other.svc.Update(onDevice(ctx), elsewhere)
				require.NoError(t, err)
				fake.Set(folder+"/"+b.Name, fake.Body("other/"+other.backUp(t).Name))
			}

			_, err = in.svc.Restore(ctx, b.ID, tt.confirm(b))
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.ErrorContains(t, err, tt.wantMsg)
			}
			in.svc.Wait()
			assert.False(t, staged(in))
			assert.Zero(t, in.restarts.Load())
			if tt.wantErr != nil {
				return
			}
			v, err := in.svc.View(ctx)
			require.NoError(t, err)
			require.NotNil(t, v.Restore)
			assert.Equal(t, backups.RestoreFailed, v.Restore.State)
			assert.Contains(t, v.Restore.Error, tt.wantMsg)
			assert.Nil(t, in.swap(t), "the next start has nothing to swap")
		})
	}
}

// Retention: after each completed backup only the newest Keep stay, in the bucket and in the list.
func TestRunNow_PastKeep_DeletesTheOldestFromTheBucketAndTheList(t *testing.T) {
	fake, patch := newBucket(t)
	in := newInstance(t)
	patch.Keep = ptr(2)
	_, err := in.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)

	first, second, third := in.backUp(t), in.backUp(t), in.backUp(t)
	require.Equal(t, backups.StatusCompleted, third.Status, third.Error)

	assert.Equal(t, []string{folder + "/" + second.Name, folder + "/" + third.Name}, fake.Keys())
	assert.Equal(t, []string{third.Name, second.Name}, names(in.rows(t)))
	assert.NotContains(t, names(in.rows(t)), first.Name)
}

type failingFiles struct {
	backups.Files
	err error
}

func (f failingFiles) Snapshot(context.Context) (backups.Copy, error) { return backups.Copy{}, f.err }

func TestRunNow_Failing_UploadsNothingAndSaysWhyOnTheRowAndTheEvent(t *testing.T) {
	tests := []struct {
		name    string
		opts    []option
		refuse  bool
		wantMsg string
	}{
		{name: "a snapshot that fails", opts: []option{withFiles(func(f backups.Files) backups.Files {
			return failingFiles{Files: f, err: errors.New("the copy failed SQLite's integrity check: row 7 missing from index")}
		})}, wantMsg: "failed SQLite's integrity check"},
		{name: "a bucket that refuses the upload", refuse: true, wantMsg: "Access Denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake, patch := newBucket(t)
			in := newInstance(t, tt.opts...)
			_, err := in.svc.Update(onDevice(t.Context()), patch)
			require.NoError(t, err)
			fake.RefuseUploads(tt.refuse)

			b := in.backUp(t)

			assert.Equal(t, backups.StatusFailed, b.Status)
			assert.Contains(t, b.Error, tt.wantMsg)
			assert.Nil(t, b.VerifiedAt)
			assert.Empty(t, fake.Keys())
			assert.Equal(t, []string{backups.TopicSettingsChanged, backups.TopicStarted, backups.TopicFailed}, in.topics(t))
		})
	}
}

func TestRunNow_WhileOneRuns_IsRefusedAsAConflict(t *testing.T) {
	_, patch := newBucket(t)
	release := make(chan struct{})
	in := newInstance(t, withFiles(func(f backups.Files) backups.Files { return blockedFiles{Files: f, release: release} }))
	_, err := in.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)
	_, err = in.svc.RunNow(t.Context())
	require.NoError(t, err)

	_, err = in.svc.RunNow(t.Context())
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = in.svc.Remove(t.Context())
	require.ErrorIs(t, err, apperrs.ErrConflict, "the settings a running backup reads are not removed under it")

	close(release)
	in.svc.Wait()
	assert.Len(t, in.rows(t), 1)
}

// blockedFiles holds a snapshot until release closes, so a test can act while a backup runs.
// writtenFiles starts a writer as the snapshot begins, once it has committed a pair, and stops it when the snapshot ends.
type writtenFiles struct {
	backups.Files
	during *duringSnapshot
}

type duringSnapshot struct{ start func() (stop func()) }

func (f writtenFiles) Snapshot(ctx context.Context) (backups.Copy, error) {
	stop := f.during.start()
	defer stop()
	return f.Files.Snapshot(ctx)
}

type blockedFiles struct {
	backups.Files
	release chan struct{}
}

func (f blockedFiles) Snapshot(ctx context.Context) (backups.Copy, error) {
	<-f.release
	return f.Files.Snapshot(ctx)
}

func TestUpdate_Refused_SavesNothing(t *testing.T) {
	tests := []struct {
		name    string
		gate    gate
		change  func(*backups.Patch)
		wantErr error
		wantMsg string
	}{
		{name: "by someone without instance:write", gate: gate{permissions.InstanceWrite: true}, change: func(*backups.Patch) {}, wantErr: apperrs.ErrForbidden},
		{name: "a bucket that cannot be reached", change: func(p *backups.Patch) { p.Bucket = ptr("no-such-bucket") }, wantErr: apperrs.ErrInvalid, wantMsg: "could not be reached"},
		{name: "plain http off this machine", change: func(p *backups.Patch) { p.Endpoint = ptr("http://s3.example.com") }, wantErr: apperrs.ErrInvalid, wantMsg: "must use https"},
		{name: "switched on with no bucket", change: func(p *backups.Patch) { *p = backups.Patch{Enabled: ptr(true)} }, wantErr: apperrs.ErrInvalid, wantMsg: "before they can be switched on"},
		{name: "keep out of range", change: func(p *backups.Patch) { p.Keep = ptr(0) }, wantErr: apperrs.ErrInvalid, wantMsg: "from 1 to 365"},
		{name: "a folder that climbs out", change: func(p *backups.Patch) { p.Prefix = ptr("../other") }, wantErr: apperrs.ErrInvalid, wantMsg: "folder inside the bucket"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, patch := newBucket(t)
			in := newInstance(t, withGate(tt.gate))
			tt.change(&patch)

			_, err := in.svc.Update(onDevice(t.Context()), patch)

			require.ErrorIs(t, err, tt.wantErr)
			assert.ErrorContains(t, err, tt.wantMsg)
			var saved int
			require.NoError(t, in.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM backup_settings`).Scan(&saved))
			assert.Zero(t, saved)
		})
	}
}

// The patch rule, and the safe default: a save that names one field keeps the rest, the secret key included, and
// nothing is switched on until someone does.
func TestUpdate_OneField_KeepsTheRestAndTheSecretNeverComesBack(t *testing.T) {
	_, patch := newBucket(t)
	in := newInstance(t)
	saved, err := in.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)
	assert.False(t, saved.Enabled, "backups stay off until someone switches them on")
	assert.Nil(t, saved.NextRunAt)
	assert.Equal(t, backups.DefaultKeep, saved.Keep)

	got, err := in.svc.Update(onDevice(t.Context()), backups.Patch{Enabled: ptr(true), SecretAccessKey: ptr("")})
	require.NoError(t, err)

	assert.True(t, got.Enabled)
	assert.NotNil(t, got.NextRunAt)
	assert.Equal(t, bucketName, got.Bucket)
	assert.Equal(t, folder, got.Prefix)
	assert.True(t, got.SecretSet, "a blank secret keeps the saved one")
	assert.Equal(t, backups.StatusCompleted, in.backUp(t).Status, "the kept key still reaches the bucket")
}

// A fresh instance pointed at a bucket that already holds backups lists them, which is how a restore starts after a
// dead disk; other files in the bucket are left alone, and removing the settings forgets the list, never the bucket.
func TestUpdate_ABucketThatHoldsBackups_ListsThemAsFound_AndRemoveForgetsOnlyTheList(t *testing.T) {
	fake, patch := newBucket(t)
	source := newInstance(t)
	_, err := source.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)
	made := source.backUp(t)
	require.Equal(t, backups.StatusCompleted, made.Status, made.Error)
	fake.Set(folder+"/notes.txt", []byte("not a backup"))
	fake.Set("elsewhere/"+made.Name, []byte("another folder's"))
	held := fake.Keys()

	fresh := newInstance(t)
	_, err = fresh.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)

	rows := fresh.rows(t)
	require.Equal(t, []string{made.Name}, names(rows))
	assert.Equal(t, backups.OriginFound, rows[0].Origin)
	assert.Equal(t, backups.StatusCompleted, rows[0].Status)
	assert.Equal(t, made.SizeBytes, rows[0].SizeBytes)
	assert.Equal(t, made.StartedAt, rows[0].StartedAt)
	assert.Nil(t, rows[0].VerifiedAt, "this instance never opened it")

	removed, err := fresh.svc.Remove(t.Context())
	require.NoError(t, err)
	assert.Equal(t, backups.View{Keep: backups.DefaultKeep}, removed)
	assert.Empty(t, fresh.rows(t))
	assert.Equal(t, held, fake.Keys(), "the bucket keeps every object")
}

// The checks a form runs before it saves: each names one thing the key must be allowed to do, so a key that cannot
// upload fails those rows and still passes the listing, and nothing is saved or left in the bucket.
func TestCheck_NamesWhatTheKeyCannotDo_AndStoresNothing(t *testing.T) {
	tests := []struct {
		name   string
		refuse bool
		failed []string
	}{
		{name: "a key that may do everything"},
		{name: "a key that cannot upload", refuse: true, failed: []string{backups.CheckWrite, backups.CheckRead, backups.CheckDelete}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake, patch := newBucket(t)
			in := newInstance(t)
			fake.RefuseUploads(tt.refuse)

			failed := []string{}
			for _, check := range []string{backups.CheckList, backups.CheckWrite, backups.CheckRead, backups.CheckDelete} {
				_, err := in.svc.Check(t.Context(), check, patch)
				if err == nil {
					continue
				}
				require.ErrorIs(t, err, apperrs.ErrInvalid)
				assert.ErrorContains(t, err, "Access Denied", "the storage's own reason reaches the form")
				failed = append(failed, check)
			}

			assert.ElementsMatch(t, tt.failed, failed)
			assert.Empty(t, fake.Keys(), "no probe is left behind")
			v, err := in.svc.View(t.Context())
			require.NoError(t, err)
			assert.Equal(t, backups.View{Keep: backups.DefaultKeep}, v, "a check saves nothing")
		})
	}
}

func TestCheck_AnAddressTheGuardRefuses_NamesTheRuleAndNotTheAddress(t *testing.T) {
	_, patch := newBucket(t)
	patch.Endpoint = ptr("https://169.254.0.1")
	in := newInstance(t)
	for _, check := range []string{backups.CheckList, backups.CheckWrite, backups.CheckRead, backups.CheckDelete} {
		_, err := in.svc.Check(t.Context(), check, patch)
		require.ErrorIs(t, err, apperrs.ErrInvalid, check)
		require.ErrorContains(t, err, "the storage's address is link-local", check)
		assert.NotContains(t, err.Error(), "169.254", check)
	}
}

func TestCheck_Refused(t *testing.T) {
	_, patch := newBucket(t)
	_, err := newInstance(t).svc.Check(t.Context(), "everything", patch)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = newInstance(t).svc.Check(t.Context(), backups.CheckList, backups.Patch{Bucket: patch.Bucket})
	require.ErrorContains(t, err, "the checks need the endpoint")
	_, err = newInstance(t, withGate(gate{permissions.InstanceWrite: true})).svc.Check(t.Context(), backups.CheckList, patch)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

// Two instances that share a bucket and a folder each keep only their own backups in step: the other's are listed as
// found and never deleted, and two backups taken in the same second do not collide.
func TestRunNow_TwoInstancesInOneFolder_PruneOnlyTheirOwnBackups(t *testing.T) {
	fake, patch := newBucket(t)
	first, second := newInstance(t), newInstance(t)
	generous, strict := patch, patch
	generous.Keep, strict.Keep = ptr(30), ptr(1)
	_, err := first.svc.Update(onDevice(t.Context()), generous)
	require.NoError(t, err)
	theirs := []string{first.backUp(t).Name, first.backUp(t).Name, first.backUp(t).Name}
	_, err = second.svc.Update(onDevice(t.Context()), strict)
	require.NoError(t, err)

	older, newest := second.backUp(t), second.backUp(t)
	require.Equal(t, backups.StatusCompleted, older.Status, "the same second as the first instance's backup is no conflict: "+older.Error)
	require.Equal(t, backups.StatusCompleted, newest.Status, newest.Error)

	want := []string{}
	for _, name := range append(theirs, newest.Name) {
		want = append(want, folder+"/"+name)
	}
	assert.ElementsMatch(t, want, fake.Keys(), "Keep 1 removed the second instance's older backup and none of the first's")
	origins := map[backups.Origin]int{}
	for _, b := range second.rows(t) {
		origins[b.Origin]++
	}
	assert.Equal(t, map[backups.Origin]int{backups.OriginFound: 3, backups.OriginManual: 1}, origins)
}

// A server stopped mid-backup leaves a running row and a copy as large as the database. The next start fails the
// row with its event, so the Owners hear of it, and clears the scratch files, but never a restore that is staged.
func TestStart_AfterAStopMidBackup_FailsTheRowWithItsEventAndClearsTheScratchFiles(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "data", "nexul.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o755))
	migrated.Copy(t, dbPath)
	in := openInstance(t, dbPath)
	store := storage.New(in.db, []byte("0123456789abcdef0123456789abcdef"))
	cut := backups.Backup{ID: "b-cut", Name: "nexul-0a1b2c3d-v1.2.3-20260301T020000.db", Status: backups.StatusRunning, Origin: backups.OriginSchedule, StartedAt: time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC)}
	require.NoError(t, store.Backups.Insert(t.Context(), cut))
	dir := filepath.Dir(dbPath)
	scratch := []string{filepath.Join(dir, "backups", "snapshot.db.tmp"), filepath.Join(dir, "restore", "download.db.tmp")}
	staged := filepath.Join(dir, "restore", "pending.db")
	for _, file := range append(scratch, staged) {
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte("left by the stop"), 0o600))
	}

	in.start(t)

	rows := in.rows(t)
	require.Len(t, rows, 1)
	assert.Equal(t, backups.StatusFailed, rows[0].Status)
	assert.Contains(t, rows[0].Error, "the server stopped")
	assert.Equal(t, []string{backups.TopicFailed}, in.topics(t))
	for _, file := range scratch {
		assert.NoFileExists(t, file)
	}
	assert.FileExists(t, staged)
}

// A restore drill: a second machine saves the original's bucket and folder and restores its newest backup while the
// original keeps running. The restored database carries the original's instance id and its rows as its own, so it
// must become a new writer at the swap: otherwise both write the same object name each night, and the drill's Keep
// deletes the original's backups.
func TestRestore_OntoASecondMachineWhileTheOriginalRuns_NeverOverwritesOrPrunesTheOriginals(t *testing.T) {
	fake, patch := newBucket(t)
	var now atomic.Pointer[time.Time]
	at := func(s string) {
		v, err := time.Parse(time.RFC3339, s)
		require.NoError(t, err)
		now.Store(&v)
	}
	at("2026-03-01T02:00:00Z")
	ctx := t.Context()
	original := newInstance(t, withClock(&now))
	generous := patch
	generous.Keep = ptr(30)
	_, err := original.svc.Update(onDevice(ctx), generous)
	require.NoError(t, err)
	var theirs []backups.Backup
	for _, night := range []string{"2026-03-01T02:00:00Z", "2026-03-02T02:00:00Z", "2026-03-03T02:00:00Z"} {
		at(night)
		b := original.backUp(t)
		require.Equal(t, backups.StatusCompleted, b.Status, b.Error)
		theirs = append(theirs, b)
	}

	at("2026-03-03T10:00:00Z")
	drill := newInstance(t, withClock(&now))
	_, err = drill.svc.Update(onDevice(ctx), patch)
	require.NoError(t, err)
	var pick backups.Backup
	for _, b := range drill.rows(t) {
		if b.Name == theirs[2].Name {
			pick = b
		}
	}
	require.Equal(t, backups.OriginFound, pick.Origin)
	_, err = drill.svc.Restore(ctx, pick.ID, pick.Name)
	require.NoError(t, err)
	drill.svc.Wait()
	out := drill.swap(t)
	require.NotNil(t, out)
	require.Empty(t, out.Error)
	restored := openInstance(t, drill.dbPath, withClock(&now))
	require.NoError(t, restored.svc.RecordRestore(ctx, *out))
	restored.start(t)

	for _, b := range restored.rows(t) {
		assert.Equal(t, backups.OriginFound, b.Origin, "nothing from before the restore is the restored machine's own: "+b.Name)
	}
	_, err = restored.svc.Update(onDevice(ctx), backups.Patch{Keep: ptr(1)})
	require.NoError(t, err)
	at("2026-03-04T02:00:00Z")
	prod := original.backUp(t)
	require.Equal(t, backups.StatusCompleted, prod.Status, prod.Error)
	mine := restored.backUp(t)
	require.Equal(t, backups.StatusCompleted, mine.Status, mine.Error)
	at("2026-03-05T02:00:00Z")
	require.Equal(t, backups.StatusCompleted, restored.backUp(t).Status, "a second night, so the drill's Keep 1 has something of its own to prune")

	assert.NotEqual(t, prod.Name, mine.Name, "two machines never write one object name")
	sum := sha256.Sum256(fake.Body(folder + "/" + prod.Name))
	assert.Equal(t, prod.SHA256, hex.EncodeToString(sum[:]), "the object under the original's name is still the original's copy")
	for _, b := range theirs {
		assert.Contains(t, fake.Keys(), folder+"/"+b.Name, "the original, with Keep 30, still holds this backup")
	}
	assert.NotContains(t, fake.Keys(), folder+"/"+mine.Name, "the drill's Keep 1 pruned its own older backup")
}

// onDevice is ctx's person, or the fixture's owner when none is attached, changing a setting on their own device.
func onDevice(ctx context.Context) identity.OwnDevice {
	a, _ := identity.ActorFromCtx(ctx)
	a.ID = cmp.Or(a.ID, "u-owner")
	a.Session = true
	return identitytest.OwnDevice(identity.WithActor(ctx, a))
}

// lockedForStart takes the database as a starting server does.
func lockedForStart(t *testing.T, dbPath string) *storage.DatabaseLock {
	t.Helper()
	lock, err := storage.LockDatabase(t.Context(), dbPath, "a test")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, lock.Release()) })
	return lock
}
