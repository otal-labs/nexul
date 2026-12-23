package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
)

var retentionCutoff = time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)

func countRows(t *testing.T, s *Store, query string) int {
	t.Helper()
	var n int
	require.NoError(t, s.db.QueryRowContext(context.Background(), query).Scan(&n))
	return n
}

func TestEventRetention_DeleteProcessedBefore_DropsOnlyRowsBeforeTheCutoff(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	for id, at := range map[string]time.Time{"old-1": retentionCutoff.Add(-time.Hour), "old-2": retentionCutoff.Add(-2 * time.Hour), "new": retentionCutoff} {
		_, err := s.db.ExecContext(ctx, `INSERT INTO processed_events (event_id, processed_at) VALUES (?, ?)`, id, at.Unix())
		require.NoError(t, err)
	}

	n, err := s.EventRetention.DeleteProcessedBefore(ctx, retentionCutoff, 1)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n, "one call deletes at most limit rows")
	_, err = s.EventRetention.DeleteProcessedBefore(ctx, retentionCutoff, 10)
	require.NoError(t, err)

	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM processed_events WHERE event_id = 'new'`))
	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM processed_events`))
}

// A replay runs only the handler that failed, for as long as the dead letter is there to replay: the others' receipts and
// the event's row, with what the event was held to, outlive the retention with it.
func TestEventRetention_AnEventWithADeadLetter_KeepsItsRowAndReceiptsUntilItIsReplayed(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	old := retentionCutoff.Add(-time.Hour)
	for _, id := range []string{"ev-dead", "ev-done"} {
		insertOutboxTestRowAt(t, s, id, "chat.message.created", []byte(`{}`), old)
		require.NoError(t, s.Outbox.MarkPublished(ctx, id))
		_, err := s.db.ExecContext(ctx, `INSERT INTO processed_events (event_id, processed_at) VALUES (?, ?)`, "agent.mention:"+id, old.Unix())
		require.NoError(t, err)
	}
	require.NoError(t, s.DeadLetters.Put(ctx, deadletter.DeadLetter{ID: "ev-dead", Topic: "chat.message.created", Payload: []byte(`{}`), Error: "boom", Attempts: 3}))
	replayable := old
	purge := func() (left []int) {
		_, err := s.EventRetention.DeleteProcessedBefore(ctx, retentionCutoff, 10)
		require.NoError(t, err)
		_, err = s.EventRetention.DeleteOutboxBefore(ctx, retentionCutoff, replayable, 10)
		require.NoError(t, err)
		return []int{countRows(t, s, `SELECT COUNT(*) FROM outbox`), countRows(t, s, `SELECT COUNT(*) FROM processed_events`)}
	}

	assert.Equal(t, []int{1, 1}, purge(), "only the event without a dead letter goes")
	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM outbox WHERE id = 'ev-dead'`))

	requeued, err := s.DeadLetters.Requeue(ctx, "ev-dead")
	require.NoError(t, err)
	require.True(t, requeued)
	assert.Equal(t, []int{1, 1}, purge(), "a server stopped before the relay sent the replay purges at its next start, before the relay")
	require.NoError(t, s.Outbox.MarkPublished(ctx, "ev-dead"))
	assert.Equal(t, []int{0, 0}, purge(), "replayed, it ages out like any other")
}

// An event an automation skipped can be replayed to it for as long as any other failed event, and until it has the replay.
func TestEventRetention_AnEventAnAutomationSkipped_IsKeptForItsReplay(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	old := retentionCutoff.Add(-time.Hour)
	insertOutboxTestRowAt(t, s, "ev-1", "ticket.created", []byte(`{}`), old)
	require.NoError(t, s.Outbox.MarkPublished(ctx, "ev-1"))
	_, err := s.db.ExecContext(ctx, `INSERT INTO automations (id, workspace_id, name, kind, enabled, token_hash, token_prefix, subscriptions, created_at, updated_at) VALUES ('auto-1', 'workspace-default', 'Relay', 'custom', 0, 'h', 'p', '[]', 1, 1);
		INSERT INTO dead_letters (id, topic, payload, error, attempts, automation_id, event_id) VALUES ('ev-1:auto-1', 'ticket.created', '{}', 'boom', 3, 'auto-1', 'ev-1')`)
	require.NoError(t, err)
	purge := func(replayable time.Time) int {
		_, err := s.EventRetention.DeleteOutboxBefore(ctx, retentionCutoff, replayable, 10)
		require.NoError(t, err)
		return countRows(t, s, `SELECT COUNT(*) FROM outbox WHERE id = 'ev-1'`)
	}
	assert.Equal(t, 1, purge(old))
	requeued, err := s.DeadLetters.Requeue(ctx, "ev-1:auto-1")
	require.NoError(t, err)
	require.True(t, requeued)
	assert.Equal(t, 1, purge(old), "its replay waits for the automation")
	assert.Zero(t, purge(old.Add(time.Second)), "and not for good")
	require.NoError(t, s.DeadLetters.Put(ctx, deadletter.DeadLetter{ID: "ev-1", Topic: "ticket.created", Payload: []byte(`{}`), Error: "boom", Attempts: 3}))
	_, err = s.db.ExecContext(ctx, `UPDATE dead_letters SET automation_id = 'auto-1', event_id = 'ev-1'`)
	require.NoError(t, err)
	_, err = s.DeadLetters.Requeue(ctx, "ev-1")
	require.ErrorIs(t, err, apperrs.ErrConflict, "with its row gone it can't be replayed, and stays")
	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM dead_letters`))
}

func TestEventRetention_ADeadLetterOlderThanAReplayMayBe_LosesItsRowThenItsReceipts(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	old := retentionCutoff.Add(-time.Hour)
	insertOutboxTestRowAt(t, s, "ev-1", "chat.message.created", []byte(`{}`), old)
	require.NoError(t, s.Outbox.MarkPublished(ctx, "ev-1"))
	_, err := s.db.ExecContext(ctx, `INSERT INTO processed_events (event_id, processed_at) VALUES ('agent.mention:ev-1', ?)`, old.Unix())
	require.NoError(t, err)
	require.NoError(t, s.DeadLetters.Put(ctx, deadletter.DeadLetter{ID: "ev-1", Topic: "chat.message.created", Payload: []byte(`{}`), Error: "boom", Attempts: 3}))

	n, err := s.EventRetention.DeleteProcessedBefore(ctx, retentionCutoff, 10)
	require.NoError(t, err)
	assert.Zero(t, n, "a receipt never goes before the row, which a replay may still use")
	n, err = s.EventRetention.DeleteOutboxBefore(ctx, retentionCutoff, old.Add(time.Second), 10)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	n, err = s.EventRetention.DeleteProcessedBefore(ctx, retentionCutoff, 10)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM dead_letters`), "the dead letter itself stays")
}

func TestEventRetention_DeleteDeliveriesBefore_KeepsOneStillBeingTried(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	old, fresh := retentionCutoff.Add(-time.Hour).Unix(), retentionCutoff.Unix()
	_, err := s.db.ExecContext(ctx, `INSERT INTO integration_installs (id, name, trust_tier, webhook_url, webhook_secret, scopes, created_by, created_at) VALUES ('i1', 'Acme', 'community', 'https://hooks.example.com', '', '[]', 'alice', 1)`)
	require.NoError(t, err)
	for _, d := range []struct {
		status string
		at     int64
	}{{"delivered", old}, {"dead", old}, {"pending", old}, {"failed", old}, {"delivered", fresh}} {
		_, err := s.db.ExecContext(ctx, `INSERT INTO integration_deliveries (id, install_id, topic, event_id, payload, signature, url, status, attempts, next_attempt_at, created_at)
			VALUES (?1 || ?2, 'i1', 'doc.updated', ?1 || ?2, '{}', '', 'https://hooks.example.com', ?1, 0, 0, ?2)`, d.status, d.at)
		require.NoError(t, err)
	}

	n, err := s.EventRetention.DeleteDeliveriesBefore(ctx, retentionCutoff, 10)
	require.NoError(t, err)

	assert.Equal(t, int64(2), n)
	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM integration_deliveries WHERE status = 'pending'`))
	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM integration_deliveries WHERE status = 'failed'`))
}

func TestEventRetention_DeleteDeployLogBefore_DropsOnlyLinesBeforeTheCutoffInMilliseconds(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.Deploys.Create(ctx, newTestDeploy("dep-1")))
	lines := []deploy.LogLine{
		{TS: retentionCutoff.Add(-time.Hour).UnixMilli(), Text: "old"},
		{TS: retentionCutoff.UnixMilli(), Text: "new"},
	}
	require.NoError(t, s.Deploys.AppendLogLines(ctx, "dep-1", lines))

	_, err := s.EventRetention.DeleteDeployLogBefore(ctx, retentionCutoff, 10)
	require.NoError(t, err)

	kept, err := s.Deploys.ListLogLines(ctx, "dep-1", 0)
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, "new", kept[0].Text)
}

func TestEventRetention_DeleteOutboxBefore_KeepsTheCursorsEventAndWhatCommittedAfterIt_WhateverTheClockSaid(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	old := retentionCutoff.Add(-time.Hour)
	insertOutboxTestRowAt(t, s, "read", "t", []byte(`{}`), old)
	insertOutboxTestRowAt(t, s, "cursor", "t", []byte(`{}`), old)
	insertOutboxTestRowAt(t, s, "unread-after-the-clock-stepped-back", "t", []byte(`{}`), old.Add(-time.Hour))
	_, err := s.db.ExecContext(ctx, `UPDATE outbox SET published = 1`)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO automations (id, name, kind, enabled, subscriptions, token_hash, created_at, updated_at) VALUES ('a1', 'a1', 'k', 1, '["t"]', 'h', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, s.AutomationCursors.Set(ctx, "a1", automations.Cursor{CreatedAt: old, ID: "cursor"}))

	n, err := s.EventRetention.DeleteOutboxBefore(ctx, retentionCutoff, retentionCutoff, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	assert.Equal(t, 0, countRows(t, s, `SELECT COUNT(*) FROM outbox WHERE id = 'read'`))
}

// Only an automation that can still be handed an event holds the log back; each of the others would keep it for ever.
func TestEventRetention_DeleteOutboxBefore_OnlyAnAutomationThatCanBeHandedAnEventHoldsTheLogBack(t *testing.T) {
	tests := []struct {
		name          string
		enabled       int
		subscriptions string
		archived      any
		holds         bool
	}{
		{"on, subscribed, in a live workspace", 1, `["ticket.created"]`, nil, true},
		{"switched off", 0, `["ticket.created"]`, nil, false},
		{"subscribed to nothing", 1, `[]`, nil, false},
		{"never announced", 1, `null`, nil, false},
		{"in an archived workspace", 1, `["ticket.created"]`, 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestStore(t)
			ctx := t.Context()
			_, err := s.db.ExecContext(ctx, `INSERT INTO workspaces (id, name, slug, archived_at, created_at, updated_at) VALUES ('ws-acme', 'Acme', 'acme', ?, 1, 1)`, tt.archived)
			require.NoError(t, err)
			_, err = s.db.ExecContext(ctx, `INSERT INTO automations (id, workspace_id, name, kind, enabled, subscriptions, token_hash, created_at, updated_at) VALUES ('a1', 'ws-acme', 'a1', 'k', ?, CAST(? AS BLOB), 'h', 1, 1)`, tt.enabled, tt.subscriptions)
			require.NoError(t, err)
			_, err = s.db.ExecContext(ctx, `INSERT INTO automation_cursors (automation_id, last_created_at, last_event_id, updated_at) VALUES ('a1', 0, '', 1)`)
			require.NoError(t, err)
			insertOutboxTestRowAt(t, s, "old", "ticket.created", []byte(`{}`), retentionCutoff.Add(-time.Hour))
			require.NoError(t, s.Outbox.MarkPublished(ctx, "old"))

			_, err = s.EventRetention.DeleteOutboxBefore(ctx, retentionCutoff, retentionCutoff, 10)
			require.NoError(t, err)
			assert.Equal(t, tt.holds, countRows(t, s, `SELECT COUNT(*) FROM outbox`) == 1)
		})
	}
}

func TestEventRetention_DeleteOutboxBefore_KeepsUnpublishedAndWhatAnEnabledAutomationHasNotRead(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	old := retentionCutoff.Add(-time.Hour).Unix()
	older := retentionCutoff.Add(-2 * time.Hour).Unix()
	for _, r := range []struct {
		id        string
		at        int64
		published int
	}{
		{"published-old", older, 1},
		{"published-new", retentionCutoff.Unix(), 1},
		{"unpublished-old", older, 0},
		{"unread-by-live", old, 1},
	} {
		_, err := s.db.ExecContext(ctx, `INSERT INTO outbox (id, topic, payload, created_at, published) VALUES (?, 't', x'7b7d', ?, ?)`, r.id, r.at, r.published)
		require.NoError(t, err)
	}
	cursor := func(automationID string, enabled int, at int64) {
		_, err := s.db.ExecContext(ctx, `INSERT INTO automations (id, name, kind, enabled, subscriptions, token_hash, created_at, updated_at) VALUES (?, ?, 'k', ?, '["t"]', 'h', 1, 1)`, automationID, automationID, enabled)
		require.NoError(t, err)
		_, err = s.db.ExecContext(ctx, `INSERT INTO automation_cursors (automation_id, last_created_at, last_event_id, updated_at) VALUES (?, ?, '', 1)`, automationID, at)
		require.NoError(t, err)
	}
	cursor("live", 1, older+1)
	cursor("paused", 0, 0)
	cursor("leavers", 1, 0)
	cursor("archived", 1, 0)
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("u-leaver", "1", "alice"))
	require.NoError(t, err)
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u-leaver", auth.AccountDisabled))
	_, err = s.db.ExecContext(ctx, `UPDATE automations SET created_by = 'u-leaver' WHERE id = 'leavers';
INSERT INTO workspaces (id, name, created_at, updated_at, archived_at) VALUES ('ws-closed', 'Closed', 1, 1, 1);
UPDATE automations SET workspace_id = 'ws-closed' WHERE id = 'archived'`)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO automation_cursors (automation_id, last_created_at, last_event_id, updated_at) VALUES ('deleted', 0, '', 1)`)
	require.NoError(t, err)

	_, err = s.EventRetention.DeleteOutboxBefore(ctx, retentionCutoff, retentionCutoff, 10)
	require.NoError(t, err)

	var kept []string
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM outbox ORDER BY id`)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rows.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		kept = append(kept, id)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"published-new", "unpublished-old", "unread-by-live"}, kept,
		"the cursor of an automation that is paused, deleted, or stopped by its creator's account or its workspace does not pin the outbox; unpublished and unread rows stay")

	_, err = s.db.ExecContext(ctx, `UPDATE automations SET enabled = 0 WHERE id = 'live'`)
	require.NoError(t, err)
	_, err = s.EventRetention.DeleteOutboxBefore(ctx, retentionCutoff, retentionCutoff, 10)
	require.NoError(t, err)
	assert.Equal(t, 0, countRows(t, s, `SELECT COUNT(*) FROM outbox WHERE id = 'unread-by-live'`), "once no enabled automation is behind, the old row goes")
	assert.Equal(t, 1, countRows(t, s, `SELECT COUNT(*) FROM outbox WHERE id = 'unpublished-old'`))
}
