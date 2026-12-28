// Package migrated hands tests a copy of one migrated database built per test binary, because replaying every migration per test costs seconds under -race.
package migrated

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
)

// ImageEnv names a database Build wrote once for a whole test run (make ci sets it), so no test binary replays the migrations itself.
const ImageEnv = "NEXUL_TEST_MIGRATED_DB"

// image is a migrated database seeded with the general project, built once per test binary unless ImageEnv names one.
var image = sync.OnceValues(loadImage)

func loadImage() ([]byte, error) {
	if path := os.Getenv(ImageEnv); path != "" {
		return os.ReadFile(path)
	}
	dir, err := os.MkdirTemp("", "nexul-migrated-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }() //nolint:errcheck // a test helper: a leftover temp dir is the system's to clear
	out := filepath.Join(dir, "migrated.db")
	if err := Build(out); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

// Build writes a migrated database seeded with the general project to path.
func Build(path string) error {
	source := path + ".source"
	defer func() { _ = os.Remove(source) }() //nolint:errcheck // a test helper: a leftover source copy is the system's to clear
	testutil.Unsynced(source)
	db, err := storage.OpenDB(source)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }() //nolint:errcheck // migrations ran or failed above; the close has nothing left to report
	if err := storage.Migrate(db); err != nil {
		return err
	}
	if err := testutil.SeedGeneralProject(db); err != nil {
		return err
	}
	if _, err := db.Exec(`VACUUM INTO ?`, path); err != nil {
		return err
	}
	// VACUUM INTO writes a rollback-journal file; the first connections of a copy would race to switch it to WAL.
	copied, err := storage.OpenDB(path)
	if err != nil {
		return err
	}
	if err := copied.Ping(); err != nil {
		return err
	}
	return copied.Close()
}

// Copy writes the migrated database to path.
func Copy(t testing.TB, path string) {
	t.Helper()
	b, err := image()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, b, 0o600))
	testutil.Unsynced(path)
	t.Cleanup(func() { requireInvariants(t, path) })
}

// broken holds the tests that write a shape the use-cases refuse, to prove a read survives one from older data.
var broken sync.Map

// PlantsBrokenRows exempts t from the invariant check its database gets when it ends.
func PlantsBrokenRows(t testing.TB) {
	broken.Store(t, true)
}

// requireInvariants fails t on a broken invariant (ADR 0325) under NEXUL_INVARIANTS=1, which the nightly run sets: it adds a third to small tests.
func requireInvariants(t testing.TB, path string) {
	t.Helper()
	if _, planted := broken.LoadAndDelete(t); planted || t.Failed() || os.Getenv("NEXUL_INVARIANTS") != "1" {
		return
	}
	// A test that replaced the file with one that is no database left nothing to check.
	if head, err := os.ReadFile(path); err != nil || !bytes.HasPrefix(head, []byte("SQLite format 3\x00")) {
		return
	}
	db, err := testutil.OpenReadOnly(path)
	require.NoError(t, err)
	defer func() { _ = db.Close() }() //nolint:errcheck // a read-only database has nothing to flush on close
	got, err := storage.CheckInvariants(context.Background(), db, true)
	require.NoError(t, err)
	for _, v := range got {
		t.Errorf("database invariant broken: %s", v)
	}
}

// DB opens a private copy of the migrated database, closed when the test ends.
func DB(t testing.TB) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	Copy(t, path)
	db, err := storage.OpenDB(path)
	require.NoError(t, err)
	// Each connection parses the whole schema again, and the loops of a started server open every one the pool allows.
	db.SetMaxOpenConns(3)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

// Store is DB wrapped in the repositories, with a fixed test key.
func Store(t testing.TB) *storage.Store {
	return storage.New(DB(t), []byte("0123456789abcdef0123456789abcdef"))
}
