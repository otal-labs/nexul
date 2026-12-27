package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0608_OldAutomationsTakeNoRunByHand: an automation from before asks for nothing and has no Run button until its
// code says so, and its old runs name nobody.
func TestMigration0608_OldAutomationsTakeNoRunByHand(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0608")
	_, err := db.Exec(`
INSERT INTO automations (id, workspace_id, name, description, kind, enabled, subscriptions, config_schema, config_values, scopes, token_hash, created_at, updated_at)
VALUES ('a-1', 'workspace-default', 'Nightly', '', 'custom', 1, '["ticket.created"]', '{}', '{}', '["tickets:read"]', 'h-1', 1, 1);
INSERT INTO automation_runs (id, automation_id, event_topic, event_id, outcome, started_at, finished_at, created_at) VALUES ('r-1', 'a-1', 'ticket.created', 'e-1', 'success', 1, 2, 2);`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))

	store := New(db, nil)
	a, err := store.Automations.Get(t.Context(), "a-1")
	require.NoError(t, err)
	assert.Empty(t, a.RunInputs)
	run, err := store.AutomationRuns.Get(t.Context(), "r-1")
	require.NoError(t, err)
	assert.Empty(t, run.StartedBy)
	assert.Empty(t, run.Inputs)
}
