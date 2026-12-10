package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestMigration0236_EpisodesUpgradeWithoutARetrospective upgrades a database holding a resolved outage and error-rate
// episode: neither reads as linked, either takes a link, and a link read before another writer's never overwrites it.
func TestMigration0236_EpisodesUpgradeWithoutARetrospective(t *testing.T) {
	db := migrateBefore(t, "0236")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-acme', 'acme', 'acme', 'm', 'compose', 1, 1);
INSERT INTO service_outages (id, stack_id, service, container, started_at, ended_at) VALUES ('o-1', 's-acme', 'api', 'acme-api-1', 100, 200);
INSERT INTO error_rate_episodes (id, stack_id, started_at, ended_at, peak_percent, requests, errors, limit_percent, window_minutes, min_requests) VALUES ('e-1', 's-acme', 100, 200, 9, 100, 9, 5, 5, 20);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))
	s := New(db, testEncKey)
	ctx := t.Context()
	evt := func(id string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: id, Topic: "stack.episode_retrospective_written", Payload: map[string]string{}}
	}
	for _, id := range []string{"o-1", "e-1"} {
		ep, err := s.Episodes.Get(ctx, id)
		require.NoError(t, err)
		assert.Empty(t, ep.RetrospectiveDocID, id)
		linked, err := s.Episodes.LinkRetrospective(ctx, ep, "doc-"+id, evt("a-"+id))
		require.NoError(t, err)
		assert.True(t, linked, id)
		linked, err = s.Episodes.LinkRetrospective(ctx, ep, "doc-late", evt("b-"+id))
		require.NoError(t, err)
		assert.False(t, linked, "%s: a writer who read no link loses to the one who linked", id)
		ep, err = s.Episodes.Get(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, "doc-"+id, ep.RetrospectiveDocID)
	}
}
