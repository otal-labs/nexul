package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
)

func TestAutomationCursorsRepo_Get_MissingRow_ReturnsNotOK(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	_, ok, err := s.AutomationCursors.Get(context.Background(), "a1")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestAutomationCursorsRepo_Set_Overwrites(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	first := automations.Cursor{CreatedAt: time.Now().Truncate(time.Second).UTC(), ID: "ev-1"}
	require.NoError(t, s.AutomationCursors.Set(context.Background(), "a1", first))

	second := automations.Cursor{CreatedAt: first.CreatedAt.Add(time.Minute), ID: "ev-2"}
	insertOutboxTestRowAt(t, s, first.ID, "ticket.created", []byte(`{}`), first.CreatedAt)
	insertOutboxTestRowAt(t, s, second.ID, "ticket.created", []byte(`{}`), second.CreatedAt)
	require.NoError(t, s.AutomationCursors.Set(context.Background(), "a1", second))

	got, ok, err := s.AutomationCursors.Get(context.Background(), "a1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ev-2", got.ID)
	assert.Equal(t, second.CreatedAt, got.CreatedAt)
}

func TestAutomationCursorsRepo_Set_NeverMovesBack(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	at := time.Now().Truncate(time.Second).UTC()
	// "ev-9" committed first, though its id and its time both say later.
	insertOutboxTestRowAt(t, s, "ev-9", "ticket.created", []byte(`{}`), at.Add(time.Minute))
	insertOutboxTestRowAt(t, s, "ev-2", "ticket.created", []byte(`{}`), at)
	require.NoError(t, s.AutomationCursors.Set(context.Background(), "a1", automations.Cursor{CreatedAt: at, ID: "ev-2"}))
	require.NoError(t, s.AutomationCursors.Set(context.Background(), "a1", automations.Cursor{CreatedAt: at.Add(time.Minute), ID: "ev-9"}))

	got, ok, err := s.AutomationCursors.Get(context.Background(), "a1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ev-2", got.ID, "a late run report must not rewind past a skip")
}

// Set is for an event the automation is done with, Move for a place in the log it only got as far as.
func TestAutomationCursorsRepo_OnlyAnEventItIsDoneWithEndsItsReplay(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx, at := t.Context(), time.Now().Truncate(time.Second).UTC()
	insertOutboxTestRowAt(t, s, "ev-1", "ticket.created", []byte(`{}`), at)
	_, err := s.db.ExecContext(ctx, `INSERT INTO automations (id, workspace_id, name, kind, token_hash, created_at, updated_at) VALUES ('a1', 'workspace-default', 'Nightly', 'custom', 'h', 1, 1)`)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO automation_replays (automation_id, event_id, created_at) VALUES ('a1', 'ev-1', 1)`)
	require.NoError(t, err)
	cursor := automations.Cursor{CreatedAt: at, ID: "ev-1"}

	require.NoError(t, s.AutomationCursors.Move(ctx, "a1", cursor))
	got, _, err := s.AutomationCursors.Get(ctx, "a1")
	require.NoError(t, err)
	assert.Equal(t, cursor, got)
	assert.Equal(t, 1, count(t, s.db, `SELECT COUNT(*) FROM automation_replays`))

	require.NoError(t, s.AutomationCursors.Set(ctx, "a1", cursor))
	assert.Zero(t, count(t, s.db, `SELECT COUNT(*) FROM automation_replays`))
}

func TestAutomationCursorsRepo_Set_IsolatedPerAutomation(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.AutomationCursors.Set(context.Background(), "a1", automations.Cursor{ID: "ev-1"}))
	require.NoError(t, s.AutomationCursors.Set(context.Background(), "a2", automations.Cursor{ID: "ev-2"}))

	got1, ok, err := s.AutomationCursors.Get(context.Background(), "a1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ev-1", got1.ID)

	got2, ok, err := s.AutomationCursors.Get(context.Background(), "a2")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ev-2", got2.ID)
}

// An automation that connects the instant it may run again has missed nothing: its cursor moved in the same transaction.
func TestAutomationCursors_LetRunAgain_AreAlreadyPastWhatTheyMissed(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_700_000_000, 0).UTC()
	for name, tt := range map[string]struct{ stop, resume func(s *Store) error }{
		"its creator's account is active again": {
			func(s *Store) error { return s.Users.SetAccountStatus(t.Context(), "alice", auth.AccountDisabled) },
			func(s *Store) error { return s.Users.SetAccountStatus(t.Context(), "alice", auth.AccountActive) },
		},
		"its workspace is restored": {
			func(s *Store) error { return s.Workspaces.SetArchived(t.Context(), "workspace-default", &at, at) },
			func(s *Store) error { return s.Workspaces.SetArchived(t.Context(), "workspace-default", nil, at) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			ctx := t.Context()
			_, _, err := s.Users.UpsertUser(ctx, newTestUser("alice", "1", "alice"))
			require.NoError(t, err)
			_, err = s.db.ExecContext(ctx, `INSERT INTO automations (id, workspace_id, name, kind, enabled, created_by, token_hash, created_at, updated_at) VALUES ('auto-1', 'workspace-default', 'Nightly', 'custom', 1, 'alice', 'h', 1, 1)`)
			require.NoError(t, err)
			require.NoError(t, s.AutomationCursors.Set(ctx, "auto-1", automations.Cursor{CreatedAt: at, ID: "ev-1"}))
			require.NoError(t, tt.stop(s))
			_, err = s.db.ExecContext(ctx, `INSERT INTO outbox (id, topic, payload, created_at, published) VALUES ('ev-missed', 'ticket.created', '{}', ?, 1)`, at.Unix()+60)
			require.NoError(t, err)

			require.NoError(t, tt.resume(s))

			got, _, err := s.AutomationCursors.Get(ctx, "auto-1")
			require.NoError(t, err)
			assert.Equal(t, "ev-missed", got.ID)
		})
	}
}
