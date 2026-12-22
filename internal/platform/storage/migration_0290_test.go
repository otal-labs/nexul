package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only the thread whose ticket is in another workspace moves, and running the script again changes nothing.
func TestMigration0290_MovesOnlyThreadsLeftBehind(t *testing.T) {
	db := migrateBefore(t, "0290")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-1', 'alice', 1, 1);
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('w-globex', 'Globex', 'globex', 1, 1);
INSERT INTO projects (id, name, position, prefix, workspace_id, created_at, updated_at) VALUES
    ('p-shop', 'Shop', 0, 'SHOP', 'w-globex', 1, 1), ('p-web', 'Web', 0, 'WEB', 'workspace-default', 1, 1);
INSERT INTO tickets (id, title, body, status, position, number, project_id, created_at, updated_at) VALUES
    ('t-moved', 'Moved', '', 'open', 0, 1, 'p-shop', 1, 1),
    ('t-home', 'Home', '', 'open', 1, 1, 'p-web', 1, 1),
    ('t-loose', 'No project', '', 'open', 2, 1, NULL, 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, ticket_id, created_by, created_at, updated_at) VALUES
    ('c-moved', 'workspace-default', 'ticket_thread', '', 't-moved', 'u-1', 5, 5),
    ('c-home', 'workspace-default', 'ticket_thread', '', 't-home', 'u-1', 5, 5),
    ('c-loose', 'workspace-default', 'ticket_thread', '', 't-loose', 'u-1', 5, 5),
    ('c-general', 'workspace-default', 'channel', 'random', NULL, 'u-1', 5, 5);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))
	script, err := migrationFS.ReadFile("migrations/0290_ticket_threads_follow_their_ticket.sql")
	require.NoError(t, err)
	again, err := db.Exec(string(script))
	require.NoError(t, err)
	n, err := again.RowsAffected()
	require.NoError(t, err)
	assert.Zero(t, n, "a second run finds nothing to move")

	got := map[string]string{}
	rows, err := db.Query(`SELECT id, workspace_id FROM conversations WHERE id LIKE 'c-%' AND updated_at = 5`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	for rows.Next() {
		var id, ws string
		require.NoError(t, rows.Scan(&id, &ws))
		got[id] = ws
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]string{"c-moved": "w-globex", "c-home": "workspace-default", "c-loose": "workspace-default", "c-general": "workspace-default"}, got)
}
