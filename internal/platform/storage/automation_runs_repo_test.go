package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func newTestRun(id, automationID string, createdAt time.Time) *automations.Run {
	return &automations.Run{
		ID:           id,
		AutomationID: automationID,
		EventTopic:   "ticket.created",
		EventID:      "ev-" + id,
		Outcome:      automations.RunOutcomeSuccess,
		StartedAt:    createdAt,
		FinishedAt:   createdAt.Add(time.Second),
		DurationMS:   1000,
		Logs:         "did the thing\n",
		CreatedAt:    createdAt,
	}
}

func TestAutomationRunsRepo_Create_Get_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	now := time.Now().UTC()
	want := newTestRun("r1", "a1", now)
	want.Error = "boom"
	want.Outcome = automations.RunOutcomeCrash
	require.NoError(t, s.AutomationRuns.Create(context.Background(), want))

	got, err := s.AutomationRuns.Get(context.Background(), "r1")
	require.NoError(t, err)
	assert.Equal(t, "a1", got.AutomationID)
	assert.Equal(t, automations.RunOutcomeCrash, got.Outcome)
	assert.Equal(t, "boom", got.Error)
	assert.Equal(t, "did the thing\n", got.Logs)
	assert.Equal(t, int64(1000), got.DurationMS)
	assert.WithinDuration(t, now, got.StartedAt, time.Second)
}

func TestAutomationRunsRepo_ListByAutomation_FiltersAndOrdersNewestFirst(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	base := time.Now().UTC().Add(-time.Hour)
	require.NoError(t, s.AutomationRuns.Create(context.Background(), newTestRun("r1", "a1", base)))
	require.NoError(t, s.AutomationRuns.Create(context.Background(), newTestRun("r2", "a1", base.Add(time.Minute))))
	require.NoError(t, s.AutomationRuns.Create(context.Background(), newTestRun("r3", "a2", base.Add(2*time.Minute))))

	got, err := s.AutomationRuns.ListByAutomation(context.Background(), "a1", 10)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "r2", got[0].ID, "newest first")
	assert.Equal(t, "r1", got[1].ID)

	capped, err := s.AutomationRuns.ListByAutomation(context.Background(), "a1", 1)
	require.NoError(t, err)
	require.Len(t, capped, 1, "the limit caps the page")
	assert.Equal(t, "r2", capped[0].ID)
}

func TestAutomationRunsRepo_ListByAutomation_UnknownAutomation_ReturnsEmpty(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	got, err := s.AutomationRuns.ListByAutomation(context.Background(), "nope", 10)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestAutomationRunsRepo_DeleteOlderThan_RemovesOnlyOldRows(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	old := time.Now().UTC().Add(-40 * 24 * time.Hour)
	recent := time.Now().UTC()
	require.NoError(t, s.AutomationRuns.Create(context.Background(), newTestRun("old", "a1", old)))
	require.NoError(t, s.AutomationRuns.Create(context.Background(), newTestRun("recent", "a1", recent)))

	n, err := s.AutomationRuns.DeleteOlderThan(context.Background(), time.Now().Add(-30*24*time.Hour), 100)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	_, err = s.AutomationRuns.Get(context.Background(), "old")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.AutomationRuns.Get(context.Background(), "recent")
	require.NoError(t, err)
}

func TestAutomationRunsRepo_DeleteOlderThan_NothingToDelete_ReturnsZero(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.AutomationRuns.Create(context.Background(), newTestRun("recent", "a1", time.Now().UTC())))

	n, err := s.AutomationRuns.DeleteOlderThan(context.Background(), time.Now().Add(-30*24*time.Hour), 100)
	require.NoError(t, err)
	assert.Equal(t, int64(0), n)
}

func TestAutomationRunsRepo_ListFailedByAutomation_KeepsFailuresAndCrashesNewestFirst(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	base := time.Now().UTC().Add(-time.Hour)
	for i, outcome := range []automations.RunOutcome{automations.RunOutcomeFailure, automations.RunOutcomeSuccess, automations.RunOutcomeCrash, automations.RunOutcomeSuccess} {
		run := newTestRun(fmt.Sprintf("r%d", i), "a1", base.Add(time.Duration(i)*time.Minute))
		run.Outcome = outcome
		require.NoError(t, s.AutomationRuns.Create(context.Background(), run))
	}
	other := newTestRun("other", "a2", base)
	other.Outcome = automations.RunOutcomeFailure
	require.NoError(t, s.AutomationRuns.Create(context.Background(), other))

	got, err := s.AutomationRuns.ListFailedByAutomation(context.Background(), "a1", 10)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "r2", got[0].ID, "the crash is newest")
	assert.Equal(t, "r0", got[1].ID)

	capped, err := s.AutomationRuns.ListFailedByAutomation(context.Background(), "a1", 1)
	require.NoError(t, err)
	require.Len(t, capped, 1, "the limit counts failures, not every run")
	assert.Equal(t, "r2", capped[0].ID)
}

func TestAutomationRunsRepo_ListFailedByAutomation_ReadsThePartialIndexWithoutASort(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	rows, err := s.db.QueryContext(t.Context(), `EXPLAIN QUERY PLAN SELECT * FROM automation_runs WHERE automation_id = 'a1' AND outcome <> 'success' ORDER BY started_at DESC, id DESC LIMIT 50`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var plan string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
		plan += detail + "\n"
	}
	require.NoError(t, rows.Err())
	assert.Contains(t, plan, "idx_automation_runs_failed", "the failures view walks only the automation's failed rows")
	assert.NotContains(t, plan, "TEMP B-TREE", "the index already holds the newest-first order")
}

// The cap counts other names only, so the last step to fit can still be retried after it failed.
func TestAutomationRunsRepo_SaveStep_RefusesPastTheCapButRetriesAKeptName(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Now()
	step := func(name string, status automations.StepStatus) automations.Step {
		return automations.Step{Name: name, RunID: "run-1", Status: status, Attempts: 1, StartedAt: now, FinishedAt: now}
	}
	for i := range automations.MaxStepsPerEvent - 1 {
		require.NoError(t, s.AutomationRuns.SaveStep(ctx, "auto-1", "ev-1", step(fmt.Sprintf("s%d", i), automations.StepDone)))
	}
	require.NoError(t, s.AutomationRuns.SaveStep(ctx, "auto-1", "ev-1", step("last", automations.StepFailed)))

	err := s.AutomationRuns.SaveStep(ctx, "auto-1", "ev-1", step("one-more", automations.StepDone))
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	require.NoError(t, s.AutomationRuns.SaveStep(ctx, "auto-1", "ev-1", step("last", automations.StepDone)))
	require.NoError(t, s.AutomationRuns.SaveStep(ctx, "auto-1", "ev-2", step("one-more", automations.StepDone)), "the cap is per event")

	steps, err := s.AutomationRuns.ListSteps(ctx, "auto-1", "ev-1")
	require.NoError(t, err)
	assert.Len(t, steps, automations.MaxStepsPerEvent)
}

func TestAutomationRunsRepo_Settle_StoresTheRunAndMovesTheCursorTogetherOrNotAtAll(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	first := automations.Cursor{CreatedAt: now, ID: "ev-r1"}
	require.NoError(t, s.AutomationRuns.Settle(ctx, newTestRun("r1", "a1", now), first))
	cur, ok, err := s.AutomationCursors.Get(ctx, "a1")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ev-r1", cur.ID, "the cursor moved in the write that stored the run")

	later := automations.Cursor{CreatedAt: now.Add(time.Minute), ID: "ev-r2"}
	require.ErrorIs(t, s.AutomationRuns.Settle(ctx, newTestRun("r1", "a1", now), later), apperrs.ErrConflict)
	cur, _, err = s.AutomationCursors.Get(ctx, "a1")
	require.NoError(t, err)
	assert.Equal(t, "ev-r1", cur.ID, "a run that was not stored moves nothing: a restart cannot find one without the other")
}

func TestAutomationRunsRepo_DeleteOlderThan_DeletesAtMostLimitOfEach(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	old := time.Now().UTC().Add(-40 * 24 * time.Hour)
	for i := range 3 {
		require.NoError(t, s.AutomationRuns.Create(ctx, newTestRun(fmt.Sprintf("r%d", i), "a1", old)))
		require.NoError(t, s.AutomationRuns.SaveStep(ctx, "a1", fmt.Sprintf("ev-%d", i), automations.Step{Name: "s", RunID: "r", Status: automations.StepDone, Attempts: 1, StartedAt: old, FinishedAt: old}))
	}

	n, err := s.AutomationRuns.DeleteOlderThan(ctx, time.Now().Add(-30*24*time.Hour), 2)
	require.NoError(t, err)
	assert.Equal(t, int64(4), n, "two runs and two steps")
	n, err = s.AutomationRuns.DeleteOlderThan(ctx, time.Now().Add(-30*24*time.Hour), 2)
	require.NoError(t, err)
	assert.Equal(t, int64(2), n, "the rest")
}

// Delivery is sequential, so earlier events are settled: past the cap their oldest steps leave, never the current event's.
func TestAutomationRunsRepo_SaveStep_KeepsAnAutomationsEarlierStepsToTheCap(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	_, err := s.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO automation_steps (automation_id, event_id, name, run_id, status, started_at, finished_at)
		SELECT 'a1', 'ev-' || (i / 100), 's' || i, 'r', 'done', i, i FROM n`, automations.MaxStepsPerAutomation+150)
	require.NoError(t, err)
	_, err = s.db.ExecContext(ctx, `INSERT INTO automation_steps (automation_id, event_id, name, run_id, status, started_at, finished_at) VALUES ('a2', 'ev-0', 's', 'r', 'done', 0, 0)`)
	require.NoError(t, err)

	now := time.Now()
	require.NoError(t, s.AutomationRuns.SaveStep(ctx, "a1", "ev-new", automations.Step{Name: "first", RunID: "r", Status: automations.StepDone, Attempts: 1, StartedAt: now, FinishedAt: now}))

	count := func(where string, args ...any) int {
		var n int
		require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM automation_steps WHERE `+where, args...).Scan(&n))
		return n
	}
	assert.Equal(t, automations.MaxStepsPerAutomation, count(`automation_id = 'a1' AND event_id <> 'ev-new'`))
	assert.Equal(t, 1, count(`automation_id = 'a1' AND event_id = 'ev-new'`))
	assert.Zero(t, count(`automation_id = 'a1' AND finished_at <= 150`), "the oldest left first")
	assert.Equal(t, 1, count(`automation_id = 'a2'`), "another automation's steps are its own")
}
