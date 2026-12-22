package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/connectors"
)

// A zero time means unset: it is stored as 0, never as year 1, and reads back as the zero time.
func TestZeroTimes_StoreAsZeroAndReadBackZero(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u-1", "1", "alice"))
	require.NoError(t, err)

	require.NoError(t, s.AutomationCursors.Set(ctx, "auto-1", automations.Cursor{}))
	cursor, _, err := s.AutomationCursors.Get(ctx, "auto-1")
	require.NoError(t, err)
	assert.True(t, cursor.CreatedAt.IsZero())

	unpaired := newTestComputer("c-1", "u-1", "desk")
	unpaired.TokenExpiresAt = time.Time{}
	require.NoError(t, s.Pairing.CreateComputer(ctx, unpaired))
	computer, err := s.Pairing.GetComputer(ctx, "u-1", "c-1")
	require.NoError(t, err)
	assert.True(t, computer.TokenExpiresAt.IsZero())

	require.NoError(t, s.Connectors.SaveCredentials(ctx, connectors.Credentials{ConnectorID: "github", AccessToken: "t", ConnectedBy: "u-1"}))
	creds, err := s.Connectors.GetCredentials(ctx, "github")
	require.NoError(t, err)
	assert.True(t, creds.ExpiresAt.IsZero())
	assert.True(t, creds.ConnectedAt.IsZero())

	assert.Zero(t, count(t, s.db, `SELECT (SELECT COUNT(*) FROM automation_cursors WHERE last_created_at < 0)
		+ (SELECT COUNT(*) FROM pairing_computers WHERE token_expires_at < 0)
		+ (SELECT COUNT(*) FROM connector_credentials WHERE expires_at < 0 OR connected_at < 0)`))
}
