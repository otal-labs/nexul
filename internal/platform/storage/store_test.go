package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
)

var (
	templateOnce sync.Once
	templatePath string
	templateErr  error
)

// migratedTemplate migrates one database per test binary; replaying every
// migration per test costs ~2s under -race, which pushed this package past
// Go's 10-minute test timeout in CI.
func migratedTemplate(t testing.TB) string {
	t.Helper()
	templateOnce.Do(func() {
		f, err := os.CreateTemp("", "nexul-storage-template-*.db")
		if err != nil {
			templateErr = err
			return
		}
		templatePath = f.Name()
		testutil.Unsynced(templatePath)
		if err := f.Close(); err != nil {
			templateErr = err
			return
		}
		db, err := OpenDB(templatePath)
		if err != nil {
			templateErr = err
			return
		}
		defer func() {
			if cerr := db.Close(); cerr != nil {
				templateErr = errors.Join(templateErr, cerr)
			}
		}()
		if err := Migrate(db); err != nil {
			templateErr = err
			return
		}
		if err := testutil.SeedGeneralProject(db); err != nil {
			templateErr = err
			return
		}
		// A truncating checkpoint folds the WAL into the main file so the copy below is complete on its own.
		_, templateErr = db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	})
	require.NoError(t, templateErr, "build migrated template db")
	return templatePath
}

const pageSize = 4096

// migrationSnapshots holds the database as it stands before each embedded migration (index i) and after the last
// (index len), built in one pass so a migration test copies one instead of replaying its predecessors. Neighbours share
// the pages a migration left alone: whole files came to 730 MB in every test process.
var migrationSnapshots = sync.OnceValues(func() (snapshots [][][]byte, err error) {
	dir, err := os.MkdirTemp("", "nexul-storage-chain-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	versions, err := embeddedVersions()
	if err != nil {
		return nil, err
	}
	chain := filepath.Join(dir, "chain.db")
	testutil.Unsynced(chain)
	db, err := OpenDB(chain)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := ensureMigrationsTable(db); err != nil {
		return nil, err
	}
	snapshot := func() error {
		// A truncating checkpoint folds the WAL into the main file so the copy is complete on its own.
		if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			return err
		}
		data, err := os.ReadFile(chain)
		if err != nil {
			return err
		}
		var before [][]byte
		if len(snapshots) > 0 {
			before = snapshots[len(snapshots)-1]
		}
		var pages [][]byte
		for page := range slices.Chunk(data, pageSize) {
			if i := len(pages); i < len(before) && bytes.Equal(before[i], page) {
				pages = append(pages, before[i])
				continue
			}
			pages = append(pages, bytes.Clone(page))
		}
		snapshots = append(snapshots, pages)
		return nil
	}
	for _, v := range versions {
		if err := snapshot(); err != nil {
			return nil, err
		}
		script, err := migrationFS.ReadFile("migrations/" + v + ".sql")
		if err != nil {
			return nil, err
		}
		if err := applyMigration(db, v, string(script)); err != nil {
			return nil, err
		}
	}
	return snapshots, snapshot()
})

func newTestDB(t testing.TB) *sql.DB {
	t.Helper()
	data, err := os.ReadFile(migratedTemplate(t))
	require.NoError(t, err, "read template db")
	path := filepath.Join(t.TempDir(), "test.db")
	require.NoError(t, os.WriteFile(path, data, 0o600), "copy template db")
	testutil.Unsynced(path)
	db, err := OpenDB(path)
	require.NoError(t, err, "OpenDB")
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

// testEncKey is a fixed 32-byte AES key for tests.
var testEncKey = []byte("0123456789abcdef0123456789abcdef")

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return New(newTestDB(t), testEncKey)
}

func TestStore_Close(t *testing.T) {
	db, err := OpenDB(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	s := New(db, testEncKey)
	require.NoError(t, s.Close())
}

func TestClassifyWriteErr_PassesThroughNonConstraint(t *testing.T) {
	err := classifyWriteErr(context.Canceled)
	require.ErrorIs(t, err, context.Canceled)
}

func TestMain(m *testing.M) {
	code := m.Run()
	if templatePath != "" {
		if err := os.Remove(templatePath); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "remove template db:", err) // best-effort diagnostic; exit code carries the real result
		}
	}
	os.Exit(code)
}
