package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
)

// TestMigration0257_EveryMemoryStaysLiveAsItWas: a memory saved before publishing existed is published as it stands,
// so agents read exactly what they read before the upgrade.
func TestMigration0257_EveryMemoryStaysLiveAsItWas(t *testing.T) {
	db := migrateBefore(t, "0257")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('project-general', 'General', 'GEN', 0, 'workspace-default', 1, 1);
INSERT INTO memories (id, workspace_id, project_id, title, when_to_use, body, always_included, footer, version, created_by, created_at, updated_by, updated_at)
VALUES ('m-old', 'workspace-default', 'project-general', 'Deploys', 'Use when deploying.', 'Run migrations first.', 1, 1, 4, 'u-1', 10, 'u-2', 20)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))

	m, err := New(db, []byte("0123456789abcdef0123456789abcdef")).Memories.GetByID(t.Context(), "m-old")
	require.NoError(t, err)
	assert.Equal(t, memories.StatePublished, m.State)
	assert.False(t, m.UnpublishedChanges)
	assert.Equal(t, 4, m.PublishedVersion)
	assert.Equal(t, "u-2", m.PublishedBy)
	assert.Equal(t, memories.PublishedCopy{Title: "Deploys", WhenToUse: "Use when deploying.", Body: "Run migrations first.", AlwaysIncluded: true, Footer: true}, m.Published)
}
