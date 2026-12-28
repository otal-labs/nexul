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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/backups/testutil"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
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

// PersonHolds lets every proposer keep their permission; the router's test takes one away.
func (g gate) PersonHolds(context.Context, string, permissions.Action) (bool, error) {
	return true, nil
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

// The backup just taken is the oldest by its time, and still the last one to delete.
func TestRunNow_TheClockWasSetBack_KeepsTheBackupJustTaken(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	in := newInstance(t, func(c *backups.Config) {
		c.Now, c.Files = func() time.Time { return now }, smallFiles{Files: c.Files, dir: t.TempDir()}
	})
	fake, patch := newBucket(t)
	patch.Keep = ptr(2)
	_, err := in.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)
	for _, at := range []time.Duration{0, 24 * time.Hour, -30 * 24 * time.Hour, -29 * 24 * time.Hour} {
		now = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC).Add(at)

		b := in.backUp(t)

		assert.Equal(t, backups.StatusCompleted, b.Status, b.Error)
		assert.Contains(t, fake.Keys(), folder+"/"+b.Name)
		assert.LessOrEqual(t, len(fake.Keys()), 2)
	}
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
		{name: "a reason longer than the row keeps, in accents", opts: []option{withFiles(func(f backups.Files) backups.Files {
			return failingFiles{Files: f, err: errors.New(strings.Repeat("é", 151) + strings.Repeat("xé", 100))}
		})}, wantMsg: "éé"},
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
			assert.True(t, utf8.ValidString(b.Error), "cut between letters, never inside one")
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

// hangingBucket is a bucket whose uploads, downloads or listings wait: until the caller gives up when release is nil, else
// until it closes, and then the upload goes through whatever the caller did meanwhile.
type hangingBucket struct {
	backups.Bucket
	put, get, list bool
	del            bool
	release        chan struct{}
}

func (b hangingBucket) Put(ctx context.Context, name, file, sum string) error {
	if b.put && b.release == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	if b.put {
		<-b.release
	}
	return b.Bucket.Put(context.WithoutCancel(ctx), name, file, sum)
}

func (b hangingBucket) Get(ctx context.Context, name, file string) (string, error) {
	if b.get {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return b.Bucket.Get(ctx, name, file)
}

func (b hangingBucket) List(ctx context.Context) ([]backups.Object, error) {
	if b.list {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return b.Bucket.List(ctx)
}

func (b hangingBucket) Delete(ctx context.Context, name string) error {
	if b.del {
		<-ctx.Done()
		return ctx.Err()
	}
	return b.Bucket.Delete(ctx, name)
}

// smallFiles stands in for the copy of the database, whose copying and check take seconds under the race detector, for a
// test about what happens around it.
type smallFiles struct {
	backups.Files
	dir string
}

func (f smallFiles) Snapshot(context.Context) (backups.Copy, error) {
	path := filepath.Join(f.dir, "copy.db")
	return backups.Copy{Path: path, Size: 4, SHA256: "sum"}, os.WriteFile(path, []byte("copy"), 0o600)
}

// onHeldBuckets runs f on a virtual clock with an instance whose settings name held's bucket "old". f may change held,
// which has one folder of a bucket as "bucket/folder".
func onHeldBuckets(t *testing.T, held map[string]backups.Bucket, f func(t *testing.T, in *instance)) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "data", "nexul.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o755))
	migrated.Copy(t, dbPath)
	synctest.Test(t, func(t *testing.T) {
		in := openInstance(t, dbPath, func(c *backups.Config) {
			c.Files = smallFiles{Files: c.Files, dir: filepath.Dir(dbPath)}
			c.Dial = func(st backups.Settings) (backups.Bucket, error) {
				if in, ok := held[st.Bucket+"/"+st.Prefix]; ok {
					return in, nil
				}
				return held[st.Bucket], nil
			}
		})
		_, err := in.svc.Update(onDevice(t.Context()), backups.Patch{
			Endpoint: ptr("https://s3.example.com"), Bucket: ptr("old"), AccessKeyID: ptr("AKIAEXAMPLE"), SecretAccessKey: ptr("s3cret"),
		})
		require.NoError(t, err)
		f(t, in)
	})
}

// A wrong address hangs a backup and a leaked key has to go now, so neither waits for the backup. The list is the new
// bucket's from then on, also when the old one takes the copy after all.
func TestUpdate_AnotherBucketWhileABackupRuns_EndsTheBackup(t *testing.T) {
	t.Parallel()
	const inNew = "nexul-bbbbbbbb-v1.0.0-20260201T020000.db"
	for _, tt := range []struct {
		name     string
		change   backups.Patch
		uploaded bool
		want     []string
	}{
		{name: "another bucket, the upload hanging", change: backups.Patch{Bucket: ptr("new")}, want: []string{inNew}},
		{name: "another bucket, the upload going through later", change: backups.Patch{Bucket: ptr("new")}, uploaded: true, want: []string{inNew}},
		{name: "another key", change: backups.Patch{SecretAccessKey: ptr("rotated")}},
		{name: "another folder", change: backups.Patch{Prefix: ptr("elsewhere")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			held := map[string]backups.Bucket{"new": &memBucket{objects: map[string]int64{inNew: 1}}, "old": &memBucket{objects: map[string]int64{}}}
			onHeldBuckets(t, held, func(t *testing.T, in *instance) {
				hanging, release := hangingBucket{Bucket: held["old"], put: true}, make(chan struct{})
				if tt.uploaded {
					hanging.release = release
				}
				held["old"] = hanging
				b, err := in.svc.RunNow(t.Context())
				require.NoError(t, err)
				synctest.Wait()
				asked := time.Now()

				_, err = in.svc.Update(onDevice(t.Context()), tt.change)

				require.NoError(t, err)
				assert.Zero(t, time.Since(asked))
				close(release)
				in.svc.Wait()
				rows := in.rows(t)
				require.Equal(t, append([]string{b.Name}, tt.want...), names(rows))
				assert.Equal(t, backups.StatusFailed, rows[0].Status)
				assert.Contains(t, rows[0].Error, "another bucket, folder or key was saved")
				assert.Contains(t, in.topics(t), backups.TopicFailed)
				assert.NotContains(t, in.topics(t), backups.TopicCompleted)
			})
		})
	}
}

// After the upload the bucket is listed and pruned, which writes rows too.
func TestUpdate_AnotherBucketWhileABackupPrunes_LeavesTheNewBucketsList(t *testing.T) {
	t.Parallel()
	const inOld, inNew = "nexul-aaaaaaaa-v1.0.0-20260201T020000.db", "nexul-bbbbbbbb-v1.0.0-20260201T020000.db"
	for _, during := range []string{"listing", "deleting"} {
		t.Run(during, func(t *testing.T) {
			t.Parallel()
			old := &memBucket{objects: map[string]int64{inOld: 1}}
			held := map[string]backups.Bucket{"old": old, "new": &memBucket{objects: map[string]int64{inNew: 1}}}
			onHeldBuckets(t, held, func(t *testing.T, in *instance) {
				_, err := in.svc.Update(onDevice(t.Context()), backups.Patch{Keep: ptr(1)})
				require.NoError(t, err)
				require.Equal(t, backups.StatusCompleted, in.backUp(t).Status)
				asked, release := make(chan struct{}), make(chan struct{})
				held["old"] = slowList{Bucket: old, asked: asked, release: release, once: &sync.Once{}}
				if during == "deleting" {
					held["old"] = hangingBucket{Bucket: old, del: true}
				}
				b, err := in.svc.RunNow(t.Context())
				require.NoError(t, err)
				synctest.Wait()

				_, err = in.svc.Update(onDevice(t.Context()), backups.Patch{Bucket: ptr("new")})

				require.NoError(t, err)
				close(release)
				in.svc.Wait()
				rows := in.rows(t)
				require.Equal(t, []string{b.Name, inNew}, names(rows))
				assert.Equal(t, backups.StatusFailed, rows[0].Status)
			})
		})
	}
}

// A save lists the bucket first. A backup that completes meanwhile is in the bucket, though not in that listing, when only
// the key changes, and never was in the one that is saved when that is another.
func TestUpdate_ABackupCompletesWhileTheBucketIsListed_StaysOnlyWithItsBucket(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change backups.Patch
		stays  bool
	}{
		"another key":    {change: backups.Patch{SecretAccessKey: ptr("rotated")}, stays: true},
		"another bucket": {change: backups.Patch{Bucket: ptr("new")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			held := map[string]backups.Bucket{"old": &memBucket{objects: map[string]int64{}}, "new": &memBucket{objects: map[string]int64{}}}
			onHeldBuckets(t, held, func(t *testing.T, in *instance) {
				old, asked, release := held["old"], make(chan struct{}), make(chan struct{})
				for bucket, holds := range held {
					held[bucket] = slowList{Bucket: holds, asked: asked, release: release, once: &sync.Once{}}
				}
				saved := make(chan error)
				go func() {
					_, err := in.svc.Update(onDevice(t.Context()), tt.change)
					saved <- err
				}()
				<-asked
				held["old"] = old
				b := in.backUp(t)
				require.Equal(t, backups.StatusCompleted, b.Status, b.Error)
				close(release)
				require.NoError(t, <-saved)

				rows := in.rows(t)

				if !tt.stays {
					assert.Empty(t, rows)
					return
				}
				require.Equal(t, []string{b.Name}, names(rows))
				assert.Equal(t, backups.OriginManual, rows[0].Origin, "retention never deletes a found one")
			})
		})
	}
}

func TestUpdate_WhatKeepsTheBucketWhileABackupRuns_LeavesItRunning(t *testing.T) {
	t.Parallel()
	held := map[string]backups.Bucket{"old": &memBucket{objects: map[string]int64{}}}
	onHeldBuckets(t, held, func(t *testing.T, in *instance) {
		release := make(chan struct{})
		held["old"] = hangingBucket{Bucket: held["old"], put: true, release: release}
		_, err := in.svc.RunNow(t.Context())
		require.NoError(t, err)
		synctest.Wait()

		v, err := in.svc.Update(onDevice(t.Context()), backups.Patch{Keep: ptr(3), Enabled: ptr(true)})

		require.NoError(t, err)
		assert.Equal(t, 3, v.Keep)
		close(release)
		in.svc.Wait()
		assert.Equal(t, backups.StatusCompleted, in.rows(t)[0].Status, in.rows(t)[0].Error)
	})
}

func TestUpdate_AnotherBucketWhileARestoreRuns_IsRefusedUntilItEnds(t *testing.T) {
	t.Parallel()
	old := &memBucket{objects: map[string]int64{}}
	held := map[string]backups.Bucket{"old": old, "new": &memBucket{objects: map[string]int64{}}}
	onHeldBuckets(t, held, func(t *testing.T, in *instance) {
		b := in.backUp(t)
		held["old"] = hangingBucket{Bucket: old, get: true}
		_, err := in.svc.Restore(t.Context(), b.ID, b.Name)
		require.NoError(t, err)

		_, err = in.svc.Update(onDevice(t.Context()), backups.Patch{Bucket: ptr("new")})

		require.ErrorIs(t, err, apperrs.ErrConflict)
		in.svc.Wait() // until the restore's time is up
		v, err := in.svc.Update(onDevice(t.Context()), backups.Patch{Bucket: ptr("new")})
		require.NoError(t, err)
		require.NotNil(t, v.Restore)
		assert.Contains(t, v.Restore.Error, "had not ended after 6 hours")
		assert.Len(t, slices.DeleteFunc(in.topics(t), func(topic string) bool { return topic != backups.TopicRestoreChanged }), 2, "that it failed reaches the Owners")
	})
}

// Listing a bucket takes up to 20 seconds, in which another tab may save.
func TestUpdate_SettingsSavedWhileTheBucketIsListed_AreKept(t *testing.T) {
	t.Parallel()
	inFolder := map[string]string{"": "nexul-bbbbbbbb-v1.0.0-20260201T020000.db", "elsewhere": "nexul-cccccccc-v1.0.0-20260201T020000.db"}
	for _, tt := range []struct {
		name  string
		other backups.Patch
		want  string
	}{
		{name: "the nightly switched off and another number kept", other: backups.Patch{Enabled: ptr(false), Keep: ptr(3)}},
		{name: "another folder too, which is then listed", other: backups.Patch{Enabled: ptr(false), Keep: ptr(3), Prefix: ptr("elsewhere")}, want: "elsewhere"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			held := map[string]backups.Bucket{
				"old": &memBucket{objects: map[string]int64{}}, "new": &memBucket{objects: map[string]int64{inFolder[""]: 1}},
				"new/elsewhere": &memBucket{objects: map[string]int64{inFolder["elsewhere"]: 1}},
			}
			onHeldBuckets(t, held, func(t *testing.T, in *instance) {
				asked, release := make(chan struct{}), make(chan struct{})
				_, err := in.svc.Update(onDevice(t.Context()), backups.Patch{Enabled: ptr(true)})
				require.NoError(t, err)
				held["new"] = slowList{Bucket: held["new"], asked: asked, release: release, once: &sync.Once{}}
				saved := make(chan error)
				go func() {
					_, err := in.svc.Update(onDevice(t.Context()), backups.Patch{Bucket: ptr("new")})
					saved <- err
				}()
				<-asked
				_, err = in.svc.Update(onDevice(t.Context()), tt.other)
				require.NoError(t, err)
				close(release)
				require.NoError(t, <-saved)

				v, err := in.svc.View(t.Context())

				require.NoError(t, err)
				assert.Equal(t, "new", v.Bucket)
				assert.False(t, v.Enabled)
				assert.Equal(t, 3, v.Keep)
				assert.Equal(t, tt.want, v.Prefix)
				assert.Equal(t, []string{inFolder[tt.want]}, names(in.rows(t)))
			})
		})
	}
}

// The time a backup may take is up, or the server stops: what ends it must not also keep it from being written down.
func TestRunNow_CutOff_IsRecordedAsFailed(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		stop    bool
		wantMsg string
	}{
		{name: "its time is up", wantMsg: "had not ended after 6 hours"},
		{name: "the server stops", stop: true, wantMsg: "the server stopped"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			held := map[string]backups.Bucket{"old": hangingBucket{Bucket: &memBucket{objects: map[string]int64{}}, put: true}}
			onHeldBuckets(t, held, func(t *testing.T, in *instance) {
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				in.svc.Start(ctx, func() {})
				_, err := in.svc.RunNow(t.Context())
				require.NoError(t, err)
				synctest.Wait()
				if tt.stop {
					stop()
				}

				in.svc.Wait()

				b := in.rows(t)[0]
				assert.Equal(t, backups.StatusFailed, b.Status)
				assert.Contains(t, b.Error, tt.wantMsg)
				assert.Contains(t, in.topics(t), backups.TopicFailed)
				stop()
				in.svc.Close()
			})
		})
	}
}

// The copy is in the bucket by then, so a bucket that stops answering costs only the pruning.
func TestRunNow_TheBucketHangsAfterTheUpload_IsCompletedInMinutes(t *testing.T) {
	t.Parallel()
	old := &memBucket{objects: map[string]int64{}}
	held := map[string]backups.Bucket{"old": old}
	onHeldBuckets(t, held, func(t *testing.T, in *instance) {
		held["old"] = hangingBucket{Bucket: old, list: true}
		start := time.Now()

		b := in.backUp(t)

		assert.Equal(t, backups.StatusCompleted, b.Status, b.Error)
		assert.LessOrEqual(t, time.Since(start), 5*time.Minute)
	})
}

// slowList answers a listing only once release is closed, with what the bucket held when it was asked.
type slowList struct {
	backups.Bucket
	asked, release chan struct{}
	once           *sync.Once
}

func (b slowList) List(ctx context.Context) ([]backups.Object, error) {
	found, err := b.Bucket.List(ctx)
	b.once.Do(func() { close(b.asked) })
	<-b.release
	return found, err
}

// A start lists the saved bucket on its own time; settings saved meanwhile must not be answered with the old one's list.
func TestStart_TheBucketChangesWhileItIsListed_TheListIsTheNewBuckets(t *testing.T) {
	t.Parallel()
	const inOld, inNew = "nexul-aaaaaaaa-v1.0.0-20260301T020000.db", "nexul-bbbbbbbb-v1.0.0-20260302T020000.db"
	held := map[string]backups.Bucket{
		"old": &memBucket{objects: map[string]int64{inOld: 1}},
		"new": &memBucket{objects: map[string]int64{inNew: 1}},
	}
	onHeldBuckets(t, held, func(t *testing.T, in *instance) {
		asked, release := make(chan struct{}), make(chan struct{})
		require.Equal(t, []string{inOld}, names(in.rows(t)))
		held["old"] = slowList{Bucket: held["old"], asked: asked, release: release, once: &sync.Once{}}
		ctx, stop := context.WithCancel(t.Context())
		in.svc.Start(ctx, func() {})
		<-asked

		_, err := in.svc.Update(onDevice(t.Context()), backups.Patch{Bucket: ptr("new")})

		require.NoError(t, err)
		close(release)
		synctest.Wait() // the start has done what it does with the old listing, and waits for the night
		stop()
		in.svc.Close()
		assert.Equal(t, []string{inNew}, names(in.rows(t)))
	})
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
				_, err := in.svc.Check(onDevice(t.Context()), check, patch)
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
		_, err := in.svc.Check(onDevice(t.Context()), check, patch)
		require.ErrorIs(t, err, apperrs.ErrInvalid, check)
		require.ErrorContains(t, err, "the storage's address is link-local", check)
		assert.NotContains(t, err.Error(), "169.254", check)
	}
}

func TestCheck_Refused(t *testing.T) {
	_, patch := newBucket(t)
	_, err := newInstance(t).svc.Check(onDevice(t.Context()), "everything", patch)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = newInstance(t).svc.Check(onDevice(t.Context()), backups.CheckList, backups.Patch{Bucket: patch.Bucket})
	require.ErrorContains(t, err, "the checks need the endpoint")
	_, err = newInstance(t, withGate(gate{permissions.InstanceWrite: true})).svc.Check(onDevice(t.Context()), backups.CheckList, patch)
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

// duringSave runs meanwhile once between a save reading the settings and storing them, or gives it long enough to if it waits.
type duringSave struct {
	backups.Repo
	meanwhile func()
}

func (r *duringSave) SetSettings(ctx context.Context, s backups.Settings, evts ...eventbus.OutboxEvent) error {
	if run := r.meanwhile; run != nil {
		r.meanwhile = nil
		done := make(chan struct{})
		go func() { defer close(done); run() }()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	}
	return r.Repo.SetSettings(ctx, s, evts...)
}

// A save writes back every setting it read, so a key removed in between came back, and stayed in the instance.
func TestRemove_WhileAnotherTabSaves_LeavesNoKey(t *testing.T) {
	t.Parallel()
	repo := &duringSave{}
	in := newInstance(t, func(c *backups.Config) { repo.Repo, c.Repo = c.Repo, repo })
	_, patch := newBucket(t)
	_, err := in.svc.Update(onDevice(t.Context()), patch)
	require.NoError(t, err)
	removed := make(chan error, 1)
	repo.meanwhile = func() {
		_, err := in.svc.Remove(t.Context())
		removed <- err
	}

	_, err = in.svc.Update(onDevice(t.Context()), backups.Patch{Keep: ptr(3)})

	require.NoError(t, err)
	require.NoError(t, <-removed)
	v, err := in.svc.View(t.Context())
	require.NoError(t, err)
	assert.False(t, v.SecretSet)
	assert.Empty(t, v.Bucket)
}
