package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
)

// TestMigration0602_IndexesTheTextAlreadyThere upgrades tickets, docs and notes in several scripts, a merged ticket and a file
// that is no note among them: any part of a Chinese or Korean word finds each, and the plain index answers as before.
func TestMigration0602_IndexesTheTextAlreadyThere(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0602")
	_, err := db.Exec(ownersOfFiles + `
INSERT INTO tickets (id, project_id, title, body, status, number, created_at, updated_at) VALUES
    ('zh', 'p-web', '登录超时问题', '', 'open', 2, 1, 1), ('body', 'p-web', 'Login', '偶尔超时', 'open', 3, 1, 1),
    ('merged', 'p-web', '超时', '', 'open', 4, 1, 1), ('en', 'p-web', 'Login times out', '', 'open', 5, 1, 1), ('none', NULL, '', '', 'open', 0, 1, 1);
INSERT INTO ticket_merges (ticket_id, into_id, state, created_at) VALUES ('merged', 'zh', 'merged', 1);
INSERT INTO docs (id, title, body, body_md, created_at, updated_at) VALUES ('d-ko', '로그인이 느려요', '', '', 1, 1), ('d-en', 'Login', '', 'plain', 1, 1);
UPDATE attachments SET data = CAST('部署超时手册' AS BLOB) WHERE id IN ('a-2', 'a-6');`)
	require.NoError(t, err)
	const plain = `SELECT t.id, bm25(tickets_fts) FROM tickets_fts JOIN tickets t ON t.rowid = tickets_fts.rowid WHERE tickets_fts MATCH '"login"*'`
	before := sumsOf(t, db, plain)
	require.Len(t, before, 2)

	require.NoError(t, Migrate(db))

	s := New(db, nil)
	assert.Equal(t, before, sumsOf(t, db, plain))
	assert.Equal(t, []string{"body", "zh", "t-1"}, searchIDs(t, s, "超时"), "the merged one is not shown, and t-1 is found by its note")
	assert.Equal(t, []string{"ok"}, upgradeColumn(t, db, `PRAGMA integrity_check`))
	hits, err := s.Docs.Search(t.Context(), docs.DocScope{All: true}, "", "그인", 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, "d-ko", hits[0].ID)
	assert.Equal(t, 3, count(t, db, `SELECT COUNT(*) FROM tickets_fts_cjk_docsize`), "an item without these scripts costs nothing")
	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM ticket_notes_fts_cjk_docsize`), "nor does a file no message posted")
}
