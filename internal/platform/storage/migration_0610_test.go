package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0610_AnExistingPlayHasNoModel upgrades a database with a play on it: its runs still take the project's model.
func TestMigration0610_AnExistingPlayHasNoModel(t *testing.T) {
	db := migrateBefore(t, "0610")
	_, err := db.Exec(`INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-1', 'Acme', 'acme', 1, 1);
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, created_by, created_at, updated_at)
VALUES ('play-1', 'ws-1', 'Review', 'doc', '', 'Review it.', 1, NULL, '[]', 'u-1', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "0610 and every later migration apply on top, as an upgrade would")

	repo := &PlaysRepo{db: db, q: sqlcgen.New(db)}
	got, err := repo.Get(t.Context(), "play-1")
	require.NoError(t, err)
	assert.Zero(t, got.Model)
}
