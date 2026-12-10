package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0230_AMessageLinksItsTicketUntilTheTicketGoes upgrades a database holding a message: it starts with no
// ticket, and once linked, deleting the ticket clears the link and keeps the message.
func TestMigration0230_AMessageLinksItsTicketUntilTheTicketGoes(t *testing.T) {
	db := migrateBefore(t, "0230")
	for _, q := range []string{
		`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1)`,
		`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-eng', 'workspace-default', 'channel', 'eng', 'u-alice', 1, 1)`,
		`INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES ('m-bug', 'c-eng', 'u-alice', 'Login loops', 1, 1)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}

	require.NoError(t, Migrate(db))

	store := New(db, []byte("0123456789abcdef0123456789abcdef"))
	m, err := store.Chat.GetMessage(t.Context(), "m-bug")
	require.NoError(t, err)
	assert.Empty(t, m.TicketID)
	_, err = db.Exec(`INSERT INTO tickets (id, title, status, created_at, updated_at) VALUES ('t-bug', 'Login loops', 'open', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, store.Chat.SetMessageTicket(t.Context(), "m-bug", "t-bug", time.Unix(2, 0)))
	_, err = db.Exec(`DELETE FROM tickets WHERE id = 't-bug'`)
	require.NoError(t, err)
	m, err = store.Chat.GetMessage(t.Context(), "m-bug")
	require.NoError(t, err)
	assert.Empty(t, m.TicketID, "deleting the ticket clears the link")
	assert.Equal(t, "Login loops", m.Body)
}
