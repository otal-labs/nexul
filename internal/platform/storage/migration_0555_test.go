package storage

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0555_UnreadCountsReadNoMessage upgrades someone in 100 threads with 40 messages each: the counts are the
// ones from before, leaving out their own, the deleted and the read, and come from the index without a message's row.
func TestMigration0555_UnreadCountsReadNoMessage(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0555")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1), ('bob', 'bob', 1, 1);
CREATE TABLE n AS WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < 3999) SELECT i FROM n;
INSERT INTO conversations (id, workspace_id, kind, created_by, created_at, updated_at) SELECT 'c-' || i, 'workspace-default', 'group', 'bob', 1, 1 FROM n WHERE i < 100;
INSERT INTO conversation_participants (conversation_id, user_id, created_at) SELECT 'c-' || i, 'alice', 1 FROM n WHERE i < 100;
INSERT INTO conversation_unread_state (user_id, conversation_id, last_read_at) SELECT 'alice', 'c-' || i, 1000 FROM n WHERE i < 50;
INSERT INTO messages (id, conversation_id, author_id, body, deleted_at, created_at, updated_at)
SELECT 'm-' || i, 'c-' || (i % 100), iif(i / 100 % 4, 'bob', 'alice'), printf('%0400d', i), iif(i / 100 % 10, NULL, 1), i, i FROM n;`)
	require.NoError(t, err)
	unread := func(conn sqlcgen.DBTX) map[string]int64 {
		rows, err := sqlcgen.New(conn).UnreadCounts(t.Context(), sqlcgen.UnreadCountsParams{UserID: "alice", WorkspaceID: "workspace-default"})
		require.NoError(t, err)
		counts := map[string]int64{}
		for _, row := range rows {
			counts[row.Conversation.ID] = row.Count
		}
		return counts
	}
	before := unread(db)
	require.Len(t, before, 100)
	require.Less(t, before["c-1"], before["c-51"], "what she read is left out")

	require.NoError(t, Migrate(db))

	pages := pagesRead(t, db, func(conn *sql.Conn) error {
		assert.Equal(t, before, unread(conn))
		return nil
	})
	assert.LessOrEqual(t, pages, 120)
}
