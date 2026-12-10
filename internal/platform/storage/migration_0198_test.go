package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0198_ThreadsTestResultsAndNotesBecomeEvidence upgrades a ticket thread holding a person's pass, an
// agent's fails and passes from before and after the Verified by AI mark, a note, a deleted note and chat that reads like
// a result: only the results, each with who made it, and the live note become evidence.
func TestMigration0198_ThreadsTestResultsAndNotesBecomeEvidence(t *testing.T) {
	db := migrateBefore(t, "0198")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1);
INSERT INTO tickets (id, project_id, number, title, body, status, position, created_at, updated_at)
    VALUES ('t-1', 'p-web', 1, 'Login', '', 'open', 0, 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, ticket_id, created_by, created_at, updated_at)
    VALUES ('c-1', 'workspace-default', 'ticket', '', 't-1', 'u-alice', 1, 1);
INSERT INTO messages (id, conversation_id, author_id, author_kind, body, attachment_id, deleted_at, created_at, updated_at) VALUES
    ('m-pass', 'c-1', 'u-alice', 'user', 'Passed by alice on https://login.example.com', NULL, NULL, 10, 10),
    ('m-fail', 'c-1', 'u-alice', 'user', '**Verified by AI** · Test failed by Nexul · from alice' || char(10) || char(10) || '## Actual result' || char(10) || 'Blank', NULL, NULL, 20, 20),
    ('m-note', 'c-1', 'u-alice', 'agent', 'Built the fix', 'a-1', NULL, 30, 30),
    ('m-gone', 'c-1', 'u-alice', 'agent', 'Old note', 'a-2', 35, 31, 31),
    ('m-chat', 'c-1', 'u-alice', 'user', 'Test failed again? looks fine to me', NULL, NULL, 40, 40),
    ('m-old-fail', 'c-1', 'u-alice', 'user', 'Test failed by Nexul · from alice' || char(10) || char(10) || '## Actual result' || char(10) || 'Blank', NULL, NULL, 50, 50),
    ('m-old-pass', 'c-1', 'u-alice', 'user', 'Passed by Nexul · for alice on https://login.example.com', NULL, NULL, 60, 60),
    ('m-lower', 'c-1', 'u-alice', 'user', 'passed by the CI, merging now', NULL, NULL, 70, 70),
    ('m-other', 'c-1', 'u-alice', 'user', 'Passed by bob', NULL, NULL, 80, 80);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0198 applies on top, as an upgrade would")

	rows, err := db.Query(`SELECT id, kind, passed, by_agent, author, summary, heads, attachments FROM ticket_evidence WHERE ticket_id = 't-1' ORDER BY created_at`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var got []string
	for rows.Next() {
		var id, kind, author, summary, heads, attachments string
		var passed, byAgent int
		require.NoError(t, rows.Scan(&id, &kind, &passed, &byAgent, &author, &summary, &heads, &attachments))
		got = append(got, id+"|"+kind+"|"+map[int]string{0: "-", 1: "passed"}[passed]+"|"+map[int]string{0: "person", 1: "agent"}[byAgent]+"|"+author+"|"+summary+"|"+heads+"|"+attachments)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{
		"test-m-pass|test|passed|person|alice|Passed by alice on https://login.example.com||[]",
		"test-m-fail|test|-|agent|alice|**Verified by AI** · Test failed by Nexul · from alice||[]",
		"note-m-note|note|-|agent|alice|Built the fix||[\"a-1\"]",
		"test-m-old-fail|test|-|agent|alice|Test failed by Nexul · from alice||[]",
		"test-m-old-pass|test|passed|agent|alice|Passed by Nexul · for alice on https://login.example.com||[]",
	}, got, "no heads were kept, so each reads as stale; a deleted note, chat that only reads like a result, and a pass naming someone else are left out")
}
