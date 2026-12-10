package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0214_InboundMailStartsOffAndKeepsOutgoingMail upgrades an instance already sending mail: its switch stays
// on and inbound mail starts off, with no address and no secret.
func TestMigration0214_InboundMailStartsOffAndKeepsOutgoingMail(t *testing.T) {
	db := migrateBefore(t, "0214")
	_, err := db.Exec(`INSERT INTO email_settings (id, enabled, updated_by, updated_at) VALUES (1, 1, 'alice', 1)`)
	require.NoError(t, err)

	migrateUpTo(t, db, "0215")

	var enabled, inbound int
	var address, secret string
	require.NoError(t, db.QueryRow(`SELECT enabled, inbound_enabled, inbound_address, inbound_secret FROM email_settings`).Scan(&enabled, &inbound, &address, &secret))
	assert.Equal(t, 1, enabled)
	assert.Zero(t, inbound)
	assert.Empty(t, address+secret)
}
