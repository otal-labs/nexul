package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0265_LeavesEveryMessageAnOrdinaryOne upgrades a channel with a message in it: the message reads back with
// no ask, so nothing it says becomes a question to anyone's agent.
func TestMigration0265_LeavesEveryMessageAnOrdinaryOne(t *testing.T) {
	db := migrateBefore(t, "0265")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'channel', 'backend', 'alice', 1, 1);
INSERT INTO messages (id, conversation_id, author_id, author_kind, body, mentions, created_at, updated_at) VALUES ('m-1', 'c-1', 'alice', 'agent', 'hi', '[]', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0265 and every later migration apply on top, as an upgrade would")
	m, err := New(db, testEncKey).Chat.GetMessage(t.Context(), "m-1")
	require.NoError(t, err)
	assert.Nil(t, m.Ask)
}
