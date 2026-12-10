package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestMigration0227_OpenEpisodesUpgradeUnacknowledged upgrades a database holding an open outage and an open error-rate
// episode: neither reads as acknowledged, and either takes an acknowledgement afterwards.
func TestMigration0227_OpenEpisodesUpgradeUnacknowledged(t *testing.T) {
	db := migrateBefore(t, "0227")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-acme', 'acme', 'acme', 'm', 'compose', 1, 1);
INSERT INTO service_outages (id, stack_id, service, container, started_at) VALUES ('o-1', 's-acme', 'api', 'acme-api-1', 100);
INSERT INTO error_rate_episodes (id, stack_id, started_at, peak_percent, requests, errors, limit_percent, window_minutes, min_requests) VALUES ('e-1', 's-acme', 100, 9, 100, 9, 5, 5, 20);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))
	s := New(db, testEncKey)
	ctx := t.Context()
	for _, id := range []string{"o-1", "e-1"} {
		ep, err := s.Episodes.Get(ctx, id)
		require.NoError(t, err)
		assert.Nil(t, ep.Acknowledged, id)
		now := time.Unix(200, 0)
		changed, err := s.Episodes.Acknowledge(ctx, ep, "u-1", now, now.Add(-30*time.Minute), eventbus.OutboxEvent{ID: "evt-" + id, Topic: "stack.episode_acknowledged", Payload: map[string]string{}})
		require.NoError(t, err)
		assert.True(t, changed, id)
		ep, err = s.Episodes.Get(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, ep.Acknowledged, id)
		assert.Equal(t, "u-1", ep.Acknowledged.By)
	}
}
