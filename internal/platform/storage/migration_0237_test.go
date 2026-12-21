package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestMigration0237_AnUpgradedInstanceSendsNoTracesUntilAnOwnerTurnsThemOn upgrades a database: the switch reads off with
// no row, and saving it keeps who did.
func TestMigration0237_AnUpgradedInstanceSendsNoTracesUntilAnOwnerTurnsThemOn(t *testing.T) {
	db := migrateBefore(t, "0237")

	require.NoError(t, Migrate(db), "0237 applies on top, as an upgrade would")

	repo := New(db, testEncKey).PlayTraces
	on, err := repo.Enabled(t.Context())
	require.NoError(t, err)
	assert.False(t, on)
	require.NoError(t, repo.SetEnabled(t.Context(), true, "u-owner", time.Unix(5, 0), eventbus.OutboxEvent{ID: "ev-on", Topic: "instance.play_traces_changed"}))
	on, err = repo.Enabled(t.Context())
	require.NoError(t, err)
	assert.True(t, on)
	require.NoError(t, repo.SetEnabled(t.Context(), false, "u-other", time.Unix(6, 0), eventbus.OutboxEvent{ID: "ev-off", Topic: "instance.play_traces_changed"}))
	on, err = repo.Enabled(t.Context())
	require.NoError(t, err)
	assert.False(t, on)
	var by string
	require.NoError(t, db.QueryRow(`SELECT updated_by FROM play_trace_settings`).Scan(&by))
	assert.Equal(t, "u-other", by)
}
