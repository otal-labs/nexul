package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestMigration0224_AWaitingRunCountsAsReminded upgrades a database holding a run already waiting on its question: it
// gets no reminder burst at upgrade, while a later question in the same run is reminded once, with its event.
func TestMigration0224_AWaitingRunCountsAsReminded(t *testing.T) {
	db := migrateBefore(t, "0224")
	asked := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	_, err := db.Exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at, question)
		VALUES ('tr-wait', 'workspace-default', 'play-1', 'Fix with AI', 'ticket', 't-1', 'p-1', 'u-1', 'web', 'waiting', 1, ?),
		       ('tr-done', 'workspace-default', 'play-1', 'Fix with AI', 'ticket', 't-2', 'p-1', 'u-1', 'web', 'done', 1, ?)`,
		`{"request_id":"req-1","questions":[],"asked_at":"`+asked.Format(time.RFC3339Nano)+`"}`,
		`{"request_id":"req-0","questions":[],"asked_at":"`+asked.Format(time.RFC3339Nano)+`"}`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))
	repo := New(db, []byte("0123456789abcdef0123456789abcdef")).PlayTrails

	waiting, err := repo.ListWaitingQuestions(t.Context())
	require.NoError(t, err)
	require.Len(t, waiting, 1, "only the waiting run")
	assert.Equal(t, "tr-wait", waiting[0].TrailID)
	assert.True(t, asked.Equal(waiting[0].AskedAt))
	assert.True(t, waiting[0].Reminded, "a run already waiting at upgrade is not reminded")
	marked, err := repo.MarkQuestionReminded(t.Context(), "tr-wait", asked, time.Now(), eventbus.OutboxEvent{ID: "evt-0", Topic: "play.run_waiting"})
	require.NoError(t, err)
	assert.False(t, marked)

	later := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	_, err = db.Exec(`UPDATE play_trails SET question = ? WHERE id = 'tr-wait'`, `{"request_id":"req-2","questions":[],"asked_at":"`+later.Format(time.RFC3339Nano)+`"}`)
	require.NoError(t, err)
	waiting, err = repo.ListWaitingQuestions(t.Context())
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	assert.False(t, waiting[0].Reminded, "a later question is reminded on its own")

	evt := eventbus.OutboxEvent{ID: "evt-1", Topic: "play.run_waiting", Payload: map[string]any{"reminder": true}}
	marked, err = repo.MarkQuestionReminded(t.Context(), "tr-wait", later, later.Add(time.Hour), evt)
	require.NoError(t, err)
	assert.True(t, marked)
	marked, err = repo.MarkQuestionReminded(t.Context(), "tr-wait", later, later.Add(time.Hour), eventbus.OutboxEvent{ID: "evt-2", Topic: "play.run_waiting"})
	require.NoError(t, err)
	assert.False(t, marked, "a second pass reminds no one twice")
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE id IN ('evt-0', 'evt-1', 'evt-2')`).Scan(&n))
	assert.Equal(t, 1, n, "the event is written only with the reminder")
}
