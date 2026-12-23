package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/automations"
)

// insertOutboxTestRowAt seeds an outbox row with an explicit created_at, so
// ordering and cursor tests can control which rows land on which side of a
// cursor without racing the wall clock.
func insertOutboxTestRowAt(t *testing.T, s *Store, id, topic string, payload []byte, createdAt time.Time) {
	t.Helper()
	_, err := s.db.Exec(`INSERT INTO outbox (id, topic, payload, created_at) VALUES (?, ?, ?, ?)`,
		id, topic, payload, createdAt.Unix())
	require.NoError(t, err)
}

func TestAutomationEventLogRepo_Latest_EmptyLog_ReturnsNotOK(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, ok, err := s.AutomationEventLog.Latest(context.Background())
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestAutomationEventLogRepo_Latest_ReturnsNewestRow(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	base := time.Now().UTC()
	insertOutboxTestRowAt(t, s, "e1", "ticket.created", []byte(`{}`), base)
	insertOutboxTestRowAt(t, s, "e2", "ticket.created", []byte(`{}`), base.Add(time.Minute))

	got, ok, err := s.AutomationEventLog.Latest(context.Background())
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "e2", got.ID)
}

func TestAutomationEventLogRepo_After_EmptyTopics_ReturnsNil(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	got, err := s.AutomationEventLog.After(context.Background(), nil, automations.Cursor{}, 10)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestAutomationEventLogRepo_After(t *testing.T) {
	t.Parallel()
	base := time.Now().UTC()
	minute := func(n int) time.Time { return base.Add(time.Duration(n) * time.Minute) }
	type row struct {
		id, topic string
		at        time.Time
	}
	tests := []struct {
		name   string
		rows   []row
		topics []string
		cursor automations.Cursor
		limit  int
		want   []string
	}{
		{"the zero cursor reads from the beginning", []row{{"e1", "ticket.created", minute(0)}, {"e2", "ticket.created", minute(1)}}, []string{"ticket.created"}, automations.Cursor{}, 10, []string{"e1", "e2"}},
		{"only the subscribed topics", []row{{"e1", "ticket.created", minute(0)}, {"e2", "doc.created", minute(1)}}, []string{"ticket.created"}, automations.Cursor{}, 10, []string{"e1"}},
		{"several subscribed topics past a cursor", []row{{"e1", "ticket.created", minute(0)}, {"e2", "git.pr_opened", minute(1)}, {"e3", "doc.created", minute(2)}, {"e4", "ticket.created", minute(3)}}, []string{"ticket.created", "git.pr_opened"}, automations.Cursor{CreatedAt: minute(0), ID: "e1"}, 10, []string{"e2", "e4"}},
		{"nothing up to and including the cursor", []row{{"e1", "ticket.created", minute(0)}, {"e2", "ticket.created", minute(1)}, {"e3", "ticket.created", minute(2)}}, []string{"ticket.created"}, automations.Cursor{CreatedAt: minute(1), ID: "e2"}, 10, []string{"e3"}},
		{"a cursor whose event is gone stands after the last row of its second", []row{{"e1", "ticket.created", minute(0)}, {"e2", "ticket.created", minute(1)}}, []string{"ticket.created"}, automations.Cursor{CreatedAt: minute(0), ID: "gone"}, 10, []string{"e2"}},
		{"the limit caps the page", []row{{"e1", "ticket.created", minute(0)}, {"e2", "ticket.created", minute(1)}, {"e3", "ticket.created", minute(2)}}, []string{"ticket.created"}, automations.Cursor{}, 2, []string{"e1", "e2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			for _, r := range tt.rows {
				insertOutboxTestRowAt(t, s, r.id, r.topic, []byte(`{}`), r.at)
			}
			got, err := s.AutomationEventLog.After(t.Context(), tt.topics, tt.cursor, tt.limit)
			require.NoError(t, err)
			ids := make([]string, 0, len(got))
			for _, e := range got {
				ids = append(ids, e.ID)
			}
			assert.Equal(t, tt.want, ids)
		})
	}
}

func TestAutomationEventLogRepo_After_IncludesUnpublishedRows(t *testing.T) {
	// Automations read independently of the relay's fan-out — a row that
	// hasn't been relayed yet still reaches a subscribed automation.
	t.Parallel()
	s := newTestStore(t)
	insertOutboxTestRowAt(t, s, "e1", "ticket.created", []byte(`{}`), time.Now().UTC())

	pending, err := s.Outbox.Unpublished(context.Background(), 10)
	require.NoError(t, err)
	require.Len(t, pending, 1)

	got, err := s.AutomationEventLog.After(context.Background(), []string{"ticket.created"}, automations.Cursor{}, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "e1", got[0].ID)
}

// Whatever order ids were minted in and wherever the clock stood, an automation that reads from its stored cursor gets
// every event once, in the order they committed, with commits landing between its reads.
func TestAutomationEventLogRepo_AnyIdsAndClocks_EachEventIsReadOnceInCommitOrder(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	run := 0
	rapid.Check(t, func(t *rapid.T) {
		run++
		automationID, topic := fmt.Sprintf("auto-%d", run), fmt.Sprintf("topic-%d", run)
		_, err := s.db.Exec(`INSERT INTO automations (id, name, kind, enabled, token_hash, created_at, updated_at) VALUES (?, ?, 'k', 1, ?, 1, 1)`, automationID, automationID, automationID)
		require.NoError(t, err)
		_, err = s.db.Exec(`DELETE FROM outbox`)
		require.NoError(t, err)
		var committed, read []string
		pass := func() {
			cursor, _, err := s.AutomationCursors.Get(ctx, automationID)
			require.NoError(t, err)
			settled, ok, err := s.AutomationEventLog.Settled(ctx, cursor)
			require.NoError(t, err)
			events, err := s.AutomationEventLog.After(ctx, []string{topic}, cursor, 2)
			require.NoError(t, err)
			for _, ev := range events {
				read = append(read, ev.ID)
				require.NoError(t, s.AutomationCursors.Set(ctx, automationID, automations.Cursor{CreatedAt: ev.CreatedAt, ID: ev.ID}))
			}
			if len(events) == 0 && ok {
				require.NoError(t, s.AutomationCursors.Set(ctx, automationID, settled))
			}
		}
		ids := rapid.Permutation([]string{"a", "b", "c", "d", "e", "f"}).Draw(t, "ids in commit order")
		for _, id := range ids {
			rowTopic := rapid.SampledFrom([]string{topic, "other"}).Draw(t, "topic")
			second := rapid.Int64Range(100, 102).Draw(t, "second")
			_, err := s.db.Exec(`INSERT INTO outbox (id, topic, payload, created_at) VALUES (?, ?, x'7b7d', ?)`, id, rowTopic, second)
			require.NoError(t, err)
			if rowTopic == topic {
				committed = append(committed, id)
			}
			for range rapid.IntRange(0, 2).Draw(t, "reads") {
				pass()
			}
		}
		for range len(ids) {
			pass()
		}
		assert.Equal(t, committed, read)
	})
}

func TestAutomationEventLogRepo_Settled_StopsBeforeTheNewestSecond(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	base := time.Unix(1_700_000_000, 0).UTC()
	_, ok, err := s.AutomationEventLog.Settled(t.Context(), automations.Cursor{})
	require.NoError(t, err)
	assert.False(t, ok, "an empty log has nothing settled")

	insertOutboxTestRowAt(t, s, "a", "ticket.created", []byte(`{}`), base)
	insertOutboxTestRowAt(t, s, "b", "ticket.created", []byte(`{}`), base.Add(time.Second))
	insertOutboxTestRowAt(t, s, "c", "ticket.created", []byte(`{}`), base.Add(time.Second))
	got, ok, err := s.AutomationEventLog.Settled(t.Context(), automations.Cursor{})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "a", got.ID, "the newest second is left for the next one to close")

	insertOutboxTestRowAt(t, s, "d", "ticket.created", []byte(`{}`), base.Add(2*time.Second))
	got, _, err = s.AutomationEventLog.Settled(t.Context(), automations.Cursor{})
	require.NoError(t, err)
	assert.Equal(t, "c", got.ID, "the last row of the second before the newest")
	_, ok, err = s.AutomationEventLog.Settled(t.Context(), got)
	require.NoError(t, err)
	assert.False(t, ok, "a cursor already there has nowhere to move")

	insertOutboxTestRowAt(t, s, "e", "ticket.created", []byte(`{}`), base)
	insertOutboxTestRowAt(t, s, "f", "ticket.created", []byte(`{}`), base)
	got, _, err = s.AutomationEventLog.Settled(t.Context(), automations.Cursor{})
	require.NoError(t, err)
	assert.Equal(t, "d", got.ID, "with the clock set back, the newest second still waits for the next one")
}

// TestAutomationEventLogRepo_Newest_StartsFromTheTopic: an automation's page lists the newest events of its topics, and one
// that never happened read the whole log to say so. The polls read past the cursor alone, with or without the index.
func TestAutomationEventLogRepo_Newest_StartsFromTheTopic(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	_, err := s.AutomationEventLog.Newest(t.Context(), []string{"ticket.created", "ticket.unblocked"}, 20)
	require.NoError(t, err)
	query, args := st.Last()
	plan := queryPlan(t, s.db, query, args...)
	assert.Contains(t, plan, "SEARCH outbox USING INDEX idx_outbox_topic (topic=?)", plan)

	_, err = s.AutomationEventLog.After(t.Context(), []string{"ticket.created"}, automations.Cursor{ID: "ev-1", CreatedAt: time.Now()}, 20)
	require.NoError(t, err)
	query, args = st.Last()
	plan = queryPlan(t, s.db, query, args...)
	assert.Contains(t, plan, "rowid>?)", plan)
}
