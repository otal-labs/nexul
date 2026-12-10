package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestMigration0247_KeepsResultsUnlabelledAndSeedsClassifyPressedOnly upgrades a ticket with a recorded fail: the fail
// reads unlabelled, and the workspace gets the classify play with the code's text, narrowed, starting nothing.
func TestMigration0247_KeepsResultsUnlabelledAndSeedsClassifyPressedOnly(t *testing.T) {
	db := migrateBefore(t, "0247")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1);
INSERT INTO tickets (id, project_id, number, title, body, status, position, created_at, updated_at) VALUES ('t-1', 'p-web', 1, 'Checkout', '', 'open', 0, 1, 1);
INSERT INTO ticket_evidence (id, ticket_id, kind, passed, by_agent, author, summary, heads, message_id, attachments, created_at)
    VALUES ('ev-1', 't-1', 'test', 0, 0, 'alice', 'Test failed', '', '', '[]', 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))
	s := New(db, testEncKey)
	ctx := t.Context()

	tests, err := s.Tickets.TestHistory(ctx, "t-1")
	require.NoError(t, err)
	require.Len(t, tests, 1)
	assert.Empty(t, tests[0].Classification)

	list, err := s.Plays.List(ctx, "workspace-default")
	require.NoError(t, err)
	i := slices.IndexFunc(list, func(p *plays.Play) bool { return p.BuiltinKey == plays.ClassifyKey })
	require.GreaterOrEqual(t, i, 0)
	got := list[i]
	// When the Go text changes and this goes red, freeze the expected text here; never edit the migration, existing copies keep it.
	b := plays.Builtins()[slices.IndexFunc(plays.Builtins(), func(b plays.Builtin) bool { return b.Key == plays.ClassifyKey })]
	assert.Equal(t, []any{"Classify the failure", b.Instructions, b.Description, b.ShowWhenStage, mcptool.ToolsetTicketsDocs},
		[]any{got.Label, got.Instructions, got.Description, got.ShowWhenStage, got.Toolset})
	autoPlays, err := s.Plays.ListAutoPlays(ctx, []string{got.ID})
	require.NoError(t, err)
	assert.Empty(t, autoPlays, "it runs only when someone presses it")
}
