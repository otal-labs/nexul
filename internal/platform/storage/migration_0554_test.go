package storage

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// ownersOfFiles is one owner of each kind, a ticket's thread among them, whose notes are searched.
const ownersOfFiles = `
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-1', 'alice', 1, 1);
INSERT INTO projects (id, name, position, prefix, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 0, 'WEB', 'workspace-default', 1, 1);
INSERT INTO docs (id, title, body, created_at, updated_at) VALUES ('d-1', 'Spec', '', 1, 1);
INSERT INTO tickets (id, project_id, title, status, created_at, updated_at) VALUES ('t-1', 'p-web', 'Ticket', 'open', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'ticket_thread', 't-1', 'u-1', 1, 1);
INSERT INTO memories (id, workspace_id, project_id, title, body, created_at, updated_at) VALUES ('m-1', 'workspace-default', 'p-web', 'Note', '', 1, 1);
WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 79)
INSERT INTO attachments (id, doc_id, ticket_id, conversation_id, memory_id, name, content_type, size, data, uploaded_by, created_at)
SELECT 'a-' || i, iif(i % 4 = 0, 'd-1', NULL), iif(i % 4 = 1, 't-1', NULL), iif(i % 4 = 2, 'c-1', NULL), iif(i % 4 = 3, 'm-1', NULL),
    'file ' || i, 'image/png', i * i * 50, randomblob(i * i * 50), iif(i % 3, 'u-1', ''), 100 + i FROM n;
UPDATE attachments SET data = CAST('the deploy runbook' AS BLOB), size = 18 WHERE id = 'a-2';
INSERT INTO messages (id, conversation_id, author_id, body, attachment_id, created_at, updated_at) VALUES ('msg-1', 'c-1', 'u-1', '', 'a-2', 1, 1);`

// TestMigration0554_EveryFileIsCopiedWhole upgrades files of every owner, from empty to 300 KB: each row and byte, the
// indexes, triggers and foreign keys are there afterwards, and what the triggers do still happens.
func TestMigration0554_EveryFileIsCopiedWhole(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0554")
	_, err := db.Exec(ownersOfFiles)
	require.NoError(t, err)
	const rest = `SELECT id, COALESCE(doc_id, '') || '|' || COALESCE(ticket_id, '') || '|' || COALESCE(conversation_id, '') || '|' || COALESCE(memory_id, '') || '|' || name || '|' ||
		content_type || '|' || size || '|' || uploaded_by || '|' || created_at || '|' || typeof(data) FROM attachments`
	const files = `SELECT id, data FROM attachments`
	const objects = `SELECT type || ' ' || name, sql FROM sqlite_master WHERE name <> 'attachments'`
	const columns = `SELECT name, type || "notnull" || COALESCE(dflt_value, '') || pk FROM pragma_table_info('attachments')`
	const owners = `SELECT "from", "table" || "to" || on_delete FROM pragma_foreign_key_list('attachments')`
	queries := []string{rest, files, objects, columns, owners}
	before := map[string]map[string]string{}
	for _, q := range queries {
		before[q] = sumsOf(t, db, q)
	}
	require.Len(t, before[files], 80)

	script, err := migrationFS.ReadFile("migrations/0554_attachments_data_last.sql")
	require.NoError(t, err)
	require.NoError(t, applyMigration(db, "0554_attachments_data_last", string(script)))

	for _, q := range queries {
		assert.Equal(t, before[q], sumsOf(t, db, q), q)
	}
	assert.Equal(t, []string{"ok"}, upgradeColumn(t, db, `PRAGMA integrity_check`))
	require.NoError(t, Migrate(db))
	_, err = db.Exec(`INSERT INTO attachments (id, ticket_id, doc_id, name, content_type, size, data, created_at) VALUES ('a-two', 't-1', 'd-1', '', '', 0, x'', 1)`)
	require.ErrorContains(t, err, "CHECK constraint failed", "a file has one owner")

	searched := func(word string) []string {
		return upgradeColumn(t, db, `SELECT attachment_id FROM ticket_notes_fts WHERE ticket_notes_fts MATCH '`+word+`'`)
	}
	assert.Equal(t, []string{"a-2"}, searched("runbook"), "what was indexed before stays")
	_, err = db.Exec(`UPDATE attachments SET data = CAST('the rollback plan' AS BLOB) WHERE id = 'a-2';
		INSERT INTO messages (id, conversation_id, author_id, body, attachment_id, created_at, updated_at) VALUES ('msg-2', 'c-1', 'u-1', '', 'a-6', 1, 1)`)
	require.NoError(t, err)
	assert.Empty(t, searched("runbook"))
	assert.Equal(t, []string{"a-2"}, searched("rollback"))
	assert.Equal(t, []string{"a-2", "a-6"}, upgradeColumn(t, db, `SELECT attachment_id FROM ticket_notes_fts ORDER BY attachment_id`))
	_, err = db.Exec(`DELETE FROM tickets WHERE id = 't-1'`)
	require.NoError(t, err)
	assert.Len(t, sumsOf(t, db, files), 40, "a ticket's files and its thread's go with it")
	assert.Empty(t, upgradeColumn(t, db, `SELECT attachment_id FROM ticket_notes_fts`))
}

// TestAttachmentsRepo_ListingFilesReadsNoneOfTheirBytes counts what opening a ticket with 20 files of 200 KB costs: a
// column stored after the bytes makes the list read about a thousand pages.
func TestAttachmentsRepo_ListingFilesReadsNoneOfTheirBytes(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	_, err := db.Exec(ownersOfFiles + `UPDATE attachments SET data = randomblob(200000), size = 200000 WHERE ticket_id = 't-1'`)
	require.NoError(t, err)

	pages := pagesRead(t, db, func(conn *sql.Conn) error {
		files, err := sqlcgen.New(conn).ListAttachmentsByOwner(t.Context(), sqlcgen.ListAttachmentsByOwnerParams{TicketID: sql.NullString{String: "t-1", Valid: true}})
		assert.Len(t, files, 20)
		return err
	})

	assert.LessOrEqual(t, pages, 30)
}
