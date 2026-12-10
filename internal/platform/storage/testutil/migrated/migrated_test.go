package migrated

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage"
)

// TestImage_TakesTheRunsImageInsteadOfMigrating guards the CI run's speed: every test binary replaying the migrations
// under -race cost about half a minute each.
func TestImage_TakesTheRunsImageInsteadOfMigrating(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.db")
	require.NoError(t, os.WriteFile(path, []byte("built once for the run"), 0o600))
	t.Setenv(ImageEnv, path)

	b, err := loadImage()

	require.NoError(t, err)
	assert.Equal(t, "built once for the run", string(b))
}

func TestImage_ARunsImageThatIsGoneFailsRatherThanMigrating(t *testing.T) {
	t.Setenv(ImageEnv, filepath.Join(t.TempDir(), "missing.db"))

	_, err := loadImage()

	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestBuild_WritesAMigratedDatabaseWithTheGeneralProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.db")
	require.NoError(t, Build(path))

	db, err := storage.OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	var name string
	require.NoError(t, db.QueryRow(`SELECT name FROM projects WHERE id = 'project-general'`).Scan(&name))
	assert.Equal(t, "General", name)
}
