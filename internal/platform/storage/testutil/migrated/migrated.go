// Package migrated hands tests a copy of one migrated database built per test binary, because replaying every migration per test costs seconds under -race.
package migrated

import (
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
	defer func() { _ = os.RemoveAll(dir) }()
	out := filepath.Join(dir, "migrated.db")
	if err := Build(out); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

// Build writes a migrated database seeded with the general project to path.
func Build(path string) error {
	source := path + ".source"
	defer func() { _ = os.Remove(source) }()
	db, err := storage.OpenDB(source)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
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
}

// DB opens a private copy of the migrated database, closed when the test ends.
func DB(t testing.TB) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	Copy(t, path)
	db, err := storage.OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

// Store is DB wrapped in the repositories, with a fixed test key.
func Store(t testing.TB) *storage.Store {
	return storage.New(DB(t), []byte("0123456789abcdef0123456789abcdef"))
}
