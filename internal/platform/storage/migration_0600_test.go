package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0600_CountsOnFromEveryNumberTheProjectIsKnownToHaveUsed upgrades projects whose highest ticket was deleted or
// moved away, each leaving another trace, beside old rows that hold no number to count. A branch name is no trace.
func TestMigration0600_CountsOnFromEveryNumberTheProjectIsKnownToHaveUsed(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0600")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES
    ('p-live', 'Live', 'LIV', 0, 'workspace-default', 0, 0), ('p-gone', 'Gone', 'GON', 1, 'workspace-default', 0, 0),
    ('p-left', 'Left', 'LEF', 2, 'workspace-default', 0, 0), ('p-case', 'Case', 'CAS', 3, 'workspace-default', 0, 0),
    ('p-memo', 'Memo', 'MEM', 4, 'workspace-default', 0, 0), ('p-none', 'None', '', 5, 'workspace-default', 0, 0);
INSERT INTO tickets (id, project_id, title, status, number, created_at, updated_at) VALUES
    ('live-7', 'p-live', 'Merged away', 'open', 7, 1, 1), ('live-2', 'p-live', 'Open', 'open', 2, 1, 1), ('live-2b', 'p-live', 'Same number', 'open', 2, 1, 1),
    ('live-0', 'p-live', 'Before numbers', 'open', 0, 1, 1), ('gone-1', 'p-gone', 'Open', 'open', 1, 1, 1),
    ('was-left', 'p-live', 'Moved here', 'open', 3, 1, 1), ('memo-1', 'p-memo', 'Open', 'open', 1, 1, 1), ('alone', NULL, 'No project', 'open', 40, 1, 1);
INSERT INTO ticket_merges (ticket_id, into_id, state, created_at) VALUES ('live-7', 'live-2', 'merged', 1);
INSERT INTO outbox (id, topic, payload) VALUES
    ('e-1', 'ticket.updated', CAST('{"ticket":{"id":"gone-9","project_id":"p-gone","number":9}}' AS BLOB)),
    ('e-2', 'ticket.created', CAST('{"ticket":{"id":"gone-10","project_id":"p-gone","number":0}}' AS BLOB)),
    ('e-3', 'ticket.deleted', CAST('{"id":"gone-9"}' AS BLOB)), ('e-4', 'ticket.updated', CAST('not json' AS BLOB)),
    ('e-5', 'ticket.updated', CAST('{"ticket":{"project_id":"p-purged","number":90}}' AS BLOB)),
    ('e-6', 'webhook.received', CAST('{"ticket":{"project_id":"p-gone","number":500}}' AS BLOB));
INSERT INTO ticket_branch_links (ticket_id, branch_owner, branch_repo, branch_name, linked_at) VALUES
    ('live-2', 'acme', 'web', 'liv-2-gon-500-on-login', 1), ('live-2', 'acme', 'web', 'liv-2024-redesign', 1);
INSERT INTO plays (id, workspace_id, label, type, created_at, updated_at) VALUES ('play-1', 'workspace-default', 'Fix', 'ticket', 1, 1);
INSERT INTO play_cases (id, play_id, project_id, ticket_id, trail_id, ticket_key, title, body, check_command, created_by, created_at) VALUES
    ('c-1', 'play-1', 'p-case', 'gone', 'gone', 'CAS-31', 'Old', '', '', 'alice', 1),
    ('c-2', 'play-1', 'p-none', 'gone', 'gone', '0198a1b2-1111-7222-8333-944455556666', 'Old', '', '', 'alice', 1);
INSERT INTO memory_proposals (id, workspace_id, project_id, ticket_id, ticket_key, title, body, proposed_by, proposed_at, expires_at)
VALUES ('m-1', 'workspace-default', 'p-memo', 'was-left', 'MEM-14', 'Lesson', '', 'alice', 1, 2);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	assert.Equal(t, []string{"p-case 31", "p-gone 9", "p-left 0", "p-live 7", "p-memo 14", "p-none 0"},
		upgradeColumn(t, db, `SELECT id || ' ' || last_ticket_number FROM projects WHERE id LIKE 'p-%' ORDER BY id`))
	assert.Equal(t, []string{"alone 40", "gone-1 1", "live-0 0", "live-2 2", "live-2b 2", "live-7 7", "memo-1 1", "was-left 3"},
		upgradeColumn(t, db, `SELECT id || ' ' || number FROM tickets ORDER BY id`))
}
