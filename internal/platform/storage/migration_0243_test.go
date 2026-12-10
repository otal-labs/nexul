package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0243_ABotFromBeforeStaysAWebhookBotWithoutAnAddress upgrades an instance with a bot: it keeps posting
// through its URL, holds no mail address, and the relay can name no bot by an empty token.
func TestMigration0243_ABotFromBeforeStaysAWebhookBotWithoutAnAddress(t *testing.T) {
	db := migrateBefore(t, "0243")
	_, err := db.Exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1);
		INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-eng', 'workspace-default', 'channel', 'eng', 'alice', 1, 1);
		INSERT INTO botwebhooks (id, conversation_id, name, token, created_by, created_at, updated_at) VALUES ('bot-1', 'c-eng', 'CI', 'sealed', 'alice', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0243 applies on top, as an upgrade would")

	var kind, token, senders string
	require.NoError(t, db.QueryRow(`SELECT kind, mail_token, mail_senders FROM botwebhooks WHERE id = 'bot-1'`).Scan(&kind, &token, &senders))
	assert.Equal(t, "webhook", kind)
	assert.Empty(t, token)
	assert.Empty(t, senders)
	_, err = New(db, []byte("0123456789abcdef0123456789abcdef")).Botwebhooks.GetByMailToken(t.Context(), "")
	require.Error(t, err, "an empty token names no bot")
}
