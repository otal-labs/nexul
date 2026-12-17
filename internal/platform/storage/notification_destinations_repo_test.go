package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/workspace"
)

// A destination's URL and secret are sealed at rest; an event matches only destinations naming it exactly, in their
// project or with none; the queue holds one row per destination and event, hands out each destination's oldest due
// send only, skips the queue of a destination switched off, and the sweep keeps what is still pending.
func TestNotificationDestinationsRepo_SealsMatchesAndQueuesInOrder(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Unix(1000, 0).UTC()
	put := func(id, projectID string, enabled bool, events ...workspace.AlertEvent) {
		require.NoError(t, s.Destinations.CreateDestination(ctx, &workspace.Destination{
			ID: id, WorkspaceID: "workspace-default", Name: id, Kind: workspace.DestinationWebhook, URL: "https://hooks.example.com/T1/secret-path",
			Secret: "s3cret-signing-key", Events: events, ProjectID: projectID, Enabled: enabled, OwnerID: "u-owner", CreatedAt: now, UpdatedAt: now,
		}))
	}
	put("d-all", "", true, workspace.AlertServiceDown, workspace.AlertErrorRate)
	put("d-project", "p-1", true, workspace.AlertServiceDown)
	put("d-off", "", false, workspace.AlertServiceDown)
	put("d-deploys", "", true, workspace.AlertDeployFailed)

	var storedURL, storedSecret string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT url, secret FROM notification_destinations WHERE id = 'd-all'`).Scan(&storedURL, &storedSecret))
	assert.NotContains(t, storedURL, "secret-path")
	assert.NotContains(t, storedSecret, "s3cret")
	got, err := s.Destinations.GetDestination(ctx, "d-all")
	require.NoError(t, err)
	assert.Equal(t, "https://hooks.example.com/T1/secret-path", got.URL)
	assert.Equal(t, "hooks.example.com", got.URLHost)

	ids := func(projectID string, event workspace.AlertEvent) []string {
		ds, err := s.Destinations.DestinationsFor(ctx, "workspace-default", projectID, event)
		require.NoError(t, err)
		out := []string{}
		for _, d := range ds {
			out = append(out, d.ID)
		}
		return out
	}
	assert.Equal(t, []string{"d-all", "d-project"}, ids("p-1", workspace.AlertServiceDown))
	assert.Equal(t, []string{"d-all"}, ids("p-2", workspace.AlertServiceDown), "a project filter keeps other projects out")
	assert.Equal(t, []string{"d-all"}, ids("", workspace.AlertErrorRate))
	assert.Empty(t, ids("", "error"), "an event name inside another never matches")

	at := func(i int) time.Time { return now.Add(time.Duration(i) * time.Second) }
	row := func(id, dest, key string, i int) *workspace.Delivery {
		return &workspace.Delivery{ID: id, DestinationID: dest, EventKey: key, Event: workspace.AlertServiceDown, Title: "api crashed",
			Status: workspace.DeliveryPending, NextAttemptAt: at(i), CreatedAt: at(i)}
	}
	require.NoError(t, s.Destinations.Enqueue(ctx, []*workspace.Delivery{row("q1", "d-all", "ev-1", 1), row("q2", "d-all", "ev-2", 2), row("q3", "d-project", "ev-1", 3)}))
	require.NoError(t, s.Destinations.Enqueue(ctx, []*workspace.Delivery{row("q4", "d-all", "ev-1", 4)}), "the same event again queues nothing")

	heads := func(now time.Time) []string {
		due, err := s.Destinations.DueDeliveries(ctx, now, 50)
		require.NoError(t, err)
		out := []string{}
		for _, d := range due {
			out = append(out, d.ID)
		}
		return out
	}
	assert.Equal(t, []string{"q1", "q3"}, heads(at(10)), "each destination's oldest pending send, never its second")
	q1 := row("q1", "d-all", "ev-1", 1)
	q1.Attempts, q1.NextAttemptAt, q1.Error = 1, at(100), "the destination answered 500"
	require.NoError(t, s.Destinations.RecordAttempt(ctx, q1, 0, false))
	assert.Equal(t, []string{"q3"}, heads(at(10)), "a send waiting out its backoff holds the sends behind it")
	next, ok, err := s.Destinations.NextAttempt(ctx)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, at(3), next, "the earliest head; q2 behind q1's backoff is not next")
	q1.Status, q1.Attempts = workspace.DeliverySent, 2
	require.NoError(t, s.Destinations.RecordAttempt(ctx, q1, 0, false))
	assert.Equal(t, []string{"q2", "q3"}, heads(at(10)))

	q3 := row("q3", "d-project", "ev-1", 3)
	q3.Status = workspace.DeliveryFailed
	require.NoError(t, s.Destinations.Enqueue(ctx, []*workspace.Delivery{row("q5", "d-project", "ev-5", 5)}))
	require.NoError(t, s.Destinations.RecordAttempt(ctx, q3, workspace.DisableAfter, true))
	off, err := s.Destinations.GetDestination(ctx, "d-project")
	require.NoError(t, err)
	assert.False(t, off.Enabled)
	assert.Equal(t, workspace.DisableAfter, off.Failures)
	assert.Equal(t, []string{"q2"}, heads(at(10)), "switching off skips the queue")
	late := row("q5", "d-project", "ev-5", 5)
	late.Status = workspace.DeliverySent
	require.NoError(t, s.Destinations.RecordAttempt(ctx, late, 0, false))
	off, err = s.Destinations.GetDestination(ctx, "d-project")
	require.NoError(t, err)
	assert.Equal(t, workspace.DisableAfter, off.Failures, "an attempt that lands after the switch-off changes nothing")

	log, err := s.Destinations.Deliveries(ctx, "d-project")
	require.NoError(t, err)
	require.Len(t, log, 2)
	assert.Equal(t, workspace.DeliverySkipped, log[0].Status, "and the row it skipped stays skipped")
	list, err := s.Destinations.ListDestinations(ctx, "workspace-default")
	require.NoError(t, err)
	require.Len(t, list, 4)
	last := map[string]string{}
	for _, d := range list {
		if d.LastDelivery != nil {
			last[d.ID] = d.LastDelivery.ID
		}
	}
	assert.Equal(t, map[string]string{"d-all": "q2", "d-project": "q5"}, last)

	gone, err := s.Destinations.DeleteFinishedBefore(ctx, at(4))
	require.NoError(t, err)
	assert.Equal(t, int64(2), gone, "finished sends before the cutoff go; q2 is still pending, q5 is newer")
	require.NoError(t, s.Destinations.DeleteDestination(ctx, "d-all"))
	var left int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notification_deliveries WHERE destination_id = 'd-all'`).Scan(&left))
	assert.Zero(t, left)
}
