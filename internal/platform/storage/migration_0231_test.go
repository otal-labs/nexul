package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0231_AnInstanceTakingMailTakesNoReplies upgrades an instance with inbound mail on: replies stay off, so
// the mail people already get is unchanged until someone turns them on.
func TestMigration0231_AnInstanceTakingMailTakesNoReplies(t *testing.T) {
	db := migrateBefore(t, "0231")
	_, err := db.Exec(`INSERT INTO email_settings (id, enabled, updated_at, inbound_enabled, inbound_address) VALUES (1, 1, 1, 1, 'tickets@example.com')`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0231 applies on top, as an upgrade would")

	in, err := New(db, []byte("0123456789abcdef0123456789abcdef")).Email.Inbound(t.Context())
	require.NoError(t, err)
	assert.True(t, in.Enabled)
	assert.False(t, in.Replies)
}
