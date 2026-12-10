package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0210_InvestigateACrashGainsItsLessonStep upgrades a workspace whose Investigate a crash still holds the
// previous default, and one whose copy was edited: the first gets today's text with its lesson step, the second keeps
// its own.
func TestMigration0210_InvestigateACrashGainsItsLessonStep(t *testing.T) {
	db := migrateBefore(t, "0210")
	_, err := db.Exec(`
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-own', 'Own', 'own', 1, 1);
INSERT INTO plays (id, workspace_id, label, type, description, instructions, enabled, show_when_stage, excluded_project_ids, builtin_key, created_by, created_at, updated_at) VALUES
    ('play-own', 'ws-own', 'Investigate a crash', 'stack', '', 'Read the logs.', 1, NULL, '[]', 'investigate-crash', '', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	builtins := plays.Builtins()
	want := builtins[slices.IndexFunc(builtins, func(b plays.Builtin) bool { return b.Key == plays.InvestigateCrashKey })].Instructions
	var seeded, own string
	require.NoError(t, db.QueryRow(`SELECT instructions FROM plays WHERE workspace_id = 'workspace-default' AND builtin_key = 'investigate-crash'`).Scan(&seeded))
	require.NoError(t, db.QueryRow(`SELECT instructions FROM plays WHERE id = 'play-own'`).Scan(&own))
	assert.Equal(t, want, seeded)
	assert.Contains(t, want, "`proposed_from_ticket`", "the live constant keeps the lesson step")
	assert.Equal(t, "Read the logs.", own)
}
