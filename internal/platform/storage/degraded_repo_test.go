package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestDegradedRepo_AnEpisodeAndItsEventsLiveAndEndTogether: a refused open or a second close leaves no event behind, and open
// episodes are found by their stack and by its machine.
func TestDegradedRepo_AnEpisodeAndItsEventsLiveAndEndTogether(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedStackForContainers(t, s, "stack-1")
	stack, err := s.Stacks.GetByID(ctx, "stack-1")
	require.NoError(t, err)
	evt := func(id, topic string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: id, Topic: topic, Payload: deploy.DegradedEvent{StackID: "stack-1"}}
	}
	d := &deploy.Degraded{ID: "h-1", StackID: "stack-1", Service: "web", Container: "stack-1-web-1", StartedAt: time.Unix(100, 0).UTC(), Output: "refused"}
	require.NoError(t, s.Degraded.Open(ctx, d, evt("e-1", deploy.TopicDegradedStarted)))
	again := *d
	again.ID = "h-2"
	require.ErrorIs(t, s.Degraded.Open(ctx, &again, evt("e-2", deploy.TopicDegradedStarted)), apperrs.ErrConflict)

	require.NoError(t, s.Degraded.SetOutput(ctx, "h-1", "timed out"))
	d.Output = "timed out"
	for name, list := range map[string]func() ([]*deploy.Degraded, error){
		"stack":   func() ([]*deploy.Degraded, error) { return s.Degraded.ListOpenByStack(ctx, "stack-1") },
		"machine": func() ([]*deploy.Degraded, error) { return s.Degraded.ListOpenByMachine(ctx, stack.Machine) },
	} {
		got, err := list()
		require.NoError(t, err, name)
		assert.Equal(t, []*deploy.Degraded{d}, got, name)
	}
	elsewhere, err := s.Degraded.ListOpenByMachine(ctx, "elsewhere")
	require.NoError(t, err)
	assert.Empty(t, elsewhere)

	end := time.Unix(200, 0).UTC()
	require.NoError(t, s.Degraded.Close(ctx, "h-1", end, deploy.DegradedHealthy, evt("e-3", deploy.TopicDegradedEnded)))
	require.ErrorIs(t, s.Degraded.Close(ctx, "h-1", end, deploy.DegradedStopped, evt("e-4", deploy.TopicDegradedEnded)), apperrs.ErrNotFound)
	assert.Equal(t, []string{deploy.TopicDegradedStarted, deploy.TopicDegradedEnded}, outboxTopicsOf(t, s))

	ep, err := s.Episodes.Get(ctx, "h-1")
	require.NoError(t, err)
	d.EndedAt, d.EndedBy = &end, deploy.DegradedHealthy
	assert.Equal(t, &deploy.Episode{Kind: deploy.EpisodeKindDegraded, Degraded: d}, ep)
	linked, err := s.Episodes.LinkRetrospective(ctx, ep, "doc-1", evt("e-5", deploy.TopicEpisodeRetrospective))
	require.NoError(t, err)
	assert.True(t, linked)
	has, err := s.Episodes.HasRetrospective(ctx, "doc-1")
	require.NoError(t, err)
	assert.True(t, has)
}
