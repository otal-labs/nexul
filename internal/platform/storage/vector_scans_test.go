package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/tickets"
)

// Two reads of the vectors run at once over tickets and docs together, since each holds a connection everything shares; a
// search that gets no turn by the time it may wait answers without them, and one that does is not turned away.
func TestVectorScans_AThirdSearchWaitsItsTurnAndThenAnswersByWordsAlone(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	v, err := meaning.Pack([]float32{1, 2})
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO search_index_settings (id, url, model, generation, dims, updated_at) VALUES (1, 'http://localhost', 'small', 'g', 2, 1);
		INSERT INTO tickets (id, title, body, status, project_id, created_at, updated_at) VALUES ('t-1', 'Invoice', '', 'open', 'project-general', 1, 1);`)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO search_vectors (kind, item_id, parts, vector) VALUES ('ticket', 't-1', 1, ?)`, []byte(v))
	require.NoError(t, err)
	near := func(wait time.Duration) *meaning.Query {
		return &meaning.Query{Generation: "g", Vector: v, Until: time.Now().Add(wait)}
	}
	find := func(ctx context.Context, wait time.Duration) ([]string, error) {
		return s.Tickets.CloseTo(ctx, tickets.TicketFilter{Query: "billing"}, tickets.TicketScope{All: true}, near(wait))
	}

	require.Equal(t, 2, cap(s.Tickets.scans))
	for range cap(s.Tickets.scans) {
		require.True(t, s.Docs.scans.enter(ctx, time.Now()), "tickets and docs share the places")
	}
	ids, err := find(ctx, 20*time.Millisecond)
	require.NoError(t, err)
	assert.Empty(t, ids)
	ids, err = s.Docs.CloseTo(ctx, docs.DocFilter{Query: "billing"}, docs.DocScope{All: true}, near(0))
	require.NoError(t, err)
	assert.Empty(t, ids)

	time.AfterFunc(20*time.Millisecond, s.Docs.scans.leave)
	ids, err = find(ctx, 10*time.Second)
	require.NoError(t, err)
	assert.Equal(t, []string{"t-1"}, ids)
	ids, err = s.Tickets.CloseTo(ctx, tickets.TicketFilter{Query: "invoice"}, tickets.TicketScope{All: true}, near(10*time.Second))
	require.NoError(t, err)
	assert.Empty(t, ids, "a word match is no match by meaning")
	assert.Len(t, s.Docs.scans, 1, "each read gives its place back")
}
