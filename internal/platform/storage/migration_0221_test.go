package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0221_ResultsTakenFromTheThreadKeepTheirNote upgrades a fail read from its thread message, a pass whose
// message is one line, and a result recorded from its event: only the fail gains a note, without its screenshots.
func TestMigration0221_ResultsTakenFromTheThreadKeepTheirNote(t *testing.T) {
	db := migrateBefore(t, "0221")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1);
INSERT INTO tickets (id, project_id, number, title, body, status, position, created_at, updated_at)
    VALUES ('t-1', 'p-web', 1, 'Login', '', 'open', 0, 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, ticket_id, created_by, created_at, updated_at)
    VALUES ('c-1', 'workspace-default', 'ticket', '', 't-1', 'u-alice', 1, 1);
INSERT INTO messages (id, conversation_id, author_id, author_kind, body, created_at, updated_at) VALUES
    ('m-fail', 'c-1', 'u-alice', 'user', 'Test failed' || char(10) || char(10) || '## Actual result' || char(10) || 'Blank' || char(10) || char(10) || '## Screenshot' || char(10) || '![screenshot](/api/attachments/a-1)', 10, 10),
    ('m-pass', 'c-1', 'u-alice', 'user', 'Passed by alice', 20, 20);
INSERT INTO ticket_evidence (id, ticket_id, kind, passed, author, summary, message_id, created_at) VALUES
    ('test-m-fail', 't-1', 'test', 0, 'alice', 'Test failed', 'm-fail', 10),
    ('test-m-pass', 't-1', 'test', 1, 'alice', 'Passed by alice', 'm-pass', 20),
    ('ev-1', 't-1', 'test', 1, 'alice', 'Passed by alice', '', 30);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0221 applies on top, as an upgrade would")

	rows, err := sqlcgen.New(db).TicketTestHistory(t.Context(), "t-1")
	require.NoError(t, err)
	var got []string
	for _, row := range rows {
		got = append(got, row.ID+"|"+row.Note)
	}
	assert.Equal(t, []string{"ev-1|", "test-m-pass|", "test-m-fail|Actual result\nBlank"}, got)
}
