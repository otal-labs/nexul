package backups_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// memBucket keeps uploads in memory: a socket inside a synctest bubble would outlive it.
type memBucket struct {
	mu      sync.Mutex
	objects map[string]int64
}

func (b *memBucket) Put(_ context.Context, name, path, _ string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[name] = info.Size()
	return nil
}

func (b *memBucket) Get(context.Context, string, string) (string, error) { return "", os.ErrNotExist }

func (b *memBucket) List(context.Context) ([]backups.Object, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []backups.Object
	for name, size := range b.objects {
		out = append(out, backups.Object{Name: name, Size: size})
	}
	return out, nil
}

func (b *memBucket) Delete(_ context.Context, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.objects, name)
	return nil
}

// The schedule's two promises: nothing runs until someone switches backups on, and switched on there is one backup
// a night, not one per wake of the loop. The bubble's clock starts at midnight UTC, so 27 hours hold the catch-up
// right after start and two nightly hours.
func TestStart_Nightly_BacksUpOnceANightAndOnlyWhileSwitchedOn(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		// ahead is when a backup already in the list says it started.
		ahead string
		want  []string
	}{
		{name: "switched off", enabled: false, want: []string{}},
		{name: "switched on", enabled: true, want: []string{"2000-01-02T02:00:00Z", "2000-01-01T02:00:00Z", "2000-01-01T00:01:00Z"}},
		{
			name: "after a backup made while the clock was a year ahead", enabled: true, ahead: "2001-01-01T02:00:00Z",
			want: []string{"2001-01-01T02:00:00Z", "2000-01-02T02:00:00Z", "2000-01-01T02:00:00Z", "2000-01-01T00:01:00Z"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dbPath := filepath.Join(t.TempDir(), "data", "nexul.db")
				require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o755))
				migrated.Copy(t, dbPath)
				db, err := storage.OpenDB(dbPath)
				require.NoError(t, err)
				store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
				bucket := &memBucket{objects: map[string]int64{}}
				svc := backups.NewService(backups.Config{
					Repo: store.Backups, Files: store.BackupFiles(dbPath), Version: version, Gate: gate{},
					Dial: func(backups.Settings) (backups.Bucket, error) { return bucket, nil },
				})
				ctx, cancel := context.WithCancel(t.Context())
				_, err = svc.Update(onDevice(ctx), backups.Patch{
					Enabled: ptr(tt.enabled), Endpoint: ptr("https://s3.example.com"), Bucket: ptr(bucketName), AccessKeyID: ptr("AKIAEXAMPLE"), SecretAccessKey: ptr("s3cret"),
				})
				require.NoError(t, err)
				if tt.ahead != "" {
					at, err := time.Parse(time.RFC3339, tt.ahead)
					require.NoError(t, err)
					made := backups.Backup{ID: "ahead", Name: backups.NameFor("acme", version, at), Status: backups.StatusCompleted, Origin: backups.OriginSchedule, SizeBytes: 1, StartedAt: at, FinishedAt: &at}
					require.NoError(t, store.Backups.Insert(ctx, made))
					bucket.objects[made.Name] = 1
				}

				svc.Start(ctx, func() {})
				time.Sleep(27 * time.Hour)
				synctest.Wait()
				svc.Wait()

				rows, _, err := svc.Page(ctx, paging.Window{})
				require.NoError(t, err)
				started := []string{}
				for _, b := range rows {
					assert.Equal(t, backups.OriginSchedule, b.Origin)
					assert.Equal(t, backups.StatusCompleted, b.Status, b.Error)
					started = append(started, b.StartedAt.Format(time.RFC3339))
				}
				assert.Equal(t, tt.want, started)
				cancel()
				svc.Close()
				require.NoError(t, db.Close())
			})
		})
	}
}
