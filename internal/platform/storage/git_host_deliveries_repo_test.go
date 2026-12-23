package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
)

func TestGitHostDeliveries_OnePerHostAndARepositorysOwnInTheirOrder(t *testing.T) {
	db := newTestDB(t)
	s, ctx := New(db, testEncKey), t.Context()
	q, at := s.GitHostDeliveries, time.UnixMilli(1_800_000_000_000)
	add := func(id, host string, repo int64, after time.Duration) {
		require.NoError(t, s.Outbox.Record(ctx, id, eventbus.OutboxEvent{ID: id, Topic: gitprovider.TopicProviderEvent, Payload: map[string]string{"id": id}}))
		require.NoError(t, q.Add(ctx, gitprovider.HostDelivery{EventID: id, Host: host, RepoID: repo, NextAttempt: at.Add(after)}))
	}
	next := func() map[string]string {
		found, err := q.Next(ctx)
		require.NoError(t, err)
		out := map[string]string{}
		for _, d := range found {
			require.NotContains(t, out, d.Host)
			out[d.Host] = d.EventID
		}
		return out
	}
	add("a1", "a.example.com", 1, 0)
	add("a2", "a.example.com", 1, time.Second)
	add("a3", "a.example.com", 2, 2*time.Second)
	add("b1", "b.example.com", 1, 3*time.Second)
	add("a1", "a.example.com", 1, 0)
	assert.Equal(t, map[string]string{"a.example.com": "a1", "b.example.com": "b1"}, next())

	require.NoError(t, q.Postpone(ctx, gitprovider.HostDelivery{EventID: "a1", Attempts: 1, NextAttempt: at.Add(time.Minute)}))
	assert.Equal(t, "a3", next()["a.example.com"], "another repository goes on, and a2 waits for the one before it")
	require.NoError(t, q.Finish(ctx, "a3", nil))
	assert.Equal(t, "a1", next()["a.example.com"])

	payload, err := q.Payload(ctx, "a1")
	require.NoError(t, err)
	require.NoError(t, q.Finish(ctx, "a1", &deadletter.DeadLetter{ID: "a1", Topic: gitprovider.TopicProviderEvent, Payload: payload, Error: "down", Attempts: 10}))
	assert.Equal(t, "a2", next()["a.example.com"])
	_, err = db.Exec(`UPDATE outbox SET published = 1`)
	require.NoError(t, err)
	requeued, err := s.DeadLetters.Requeue(ctx, "a1")
	require.NoError(t, err)
	assert.True(t, requeued, "Replay hands the event to the translator again")
	_, err = q.Payload(ctx, "gone")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}
