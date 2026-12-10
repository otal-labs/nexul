package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0207_EarlierTestResultsReadWithNoDeploy upgrades a result recorded before results named their deploy:
// it reads back whole, tied to no deploy.
func TestMigration0207_EarlierTestResultsReadWithNoDeploy(t *testing.T) {
	db := migrateBefore(t, "0207")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1);
INSERT INTO tickets (id, project_id, number, title, body, status, position, created_at, updated_at)
    VALUES ('t-1', 'p-web', 1, 'Login', '', 'open', 0, 1, 1);
INSERT INTO ticket_evidence (id, ticket_id, kind, passed, author, summary, heads, created_at)
    VALUES ('e-1', 't-1', 'test', 1, 'alice', 'Passed by alice', 'aaa111', 10);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0207 applies on top, as an upgrade would")

	rows, err := sqlcgen.New(db).LatestTicketEvidence(t.Context(), []string{"t-1"})
	require.NoError(t, err)
	got, err := toEvidence(rows)
	require.NoError(t, err)
	require.Len(t, got["t-1"], 1)
	item := got["t-1"][0]
	assert.Equal(t, []string{"aaa111"}, item.Heads)
	assert.Empty(t, item.DeployID+item.Commit)
}
