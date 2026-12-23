package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/plays"
)

var shipSteps = []plays.PipelineStep{{Kind: plays.PipelinePlay, PlayID: "play-1"}, {Kind: plays.PipelineGate, Name: "Review", RoleID: "r-lead"}}

func newTestPipeline(id, name string) *plays.Pipeline {
	return &plays.Pipeline{ID: id, WorkspaceID: "ws-1", Name: name, Steps: shipSteps, UpdatedBy: "alice", UpdatedAt: boardAt}
}

func savePipeline(t *testing.T, s *Store, id, name string) *plays.Pipeline {
	t.Helper()
	p := newTestPipeline(id, name)
	require.NoError(t, s.Pipelines.SavePipeline(t.Context(), p))
	return p
}

func newTestPipelineRun(id, ticketID string, at time.Time) *plays.PipelineRun {
	return &plays.PipelineRun{
		ID: id, PipelineID: "pl-1", Name: "Ship", WorkspaceID: "ws-1", TicketID: ticketID, PersonID: "alice", Steps: shipSteps,
		State: plays.PipelineRunning, Log: []plays.PipelineEntry{}, Rev: 1, StartedAt: at, YesAt: at, ReadStranger: true,
	}
}

func startPipeline(t *testing.T, s *Store, id, ticketID string, at time.Time) *plays.PipelineRun {
	t.Helper()
	run := newTestPipelineRun(id, ticketID, at)
	require.NoError(t, s.Pipelines.StartPipelineRun(t.Context(), run, 1))
	return run
}

func TestPipelinesRepo_SavePipeline_CountsEachSaveAndRefusesAnothersName(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	require.NoError(t, s.Workspaces.Create(ctx, newTestWorkspace("ws-2", "Beta")))
	p := newTestPipeline("pl-1", "Ship")
	require.NoError(t, s.Pipelines.SavePipeline(ctx, p, noticeOf("e-1", plays.TopicPipelineChanged)))
	assert.Equal(t, 1, p.Rev)
	savePipeline(t, s, "pl-2", "Audit")
	elsewhere := newTestPipeline("pl-3", "Ship")
	elsewhere.WorkspaceID = "ws-2"
	require.NoError(t, s.Pipelines.SavePipeline(ctx, elsewhere), "a name is taken in one workspace only")

	require.ErrorIs(t, s.Pipelines.SavePipeline(ctx, newTestPipeline("pl-2", "SHIP"), noticeOf("e-2", plays.TopicPipelineChanged)), apperrs.ErrConflict)
	p.Steps, p.UpdatedBy = shipSteps[:1], "bob"
	require.NoError(t, s.Pipelines.SavePipeline(ctx, p))
	assert.Equal(t, 2, p.Rev)
	got, err := s.Pipelines.GetPipeline(ctx, "pl-1")
	require.NoError(t, err)
	assert.Equal(t, p, got)

	list, err := s.Pipelines.ListPipelines(ctx, "ws-1")
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{"Audit", "Ship"}, []string{list[0].Name, list[1].Name})
	require.NoError(t, s.Pipelines.DeletePipeline(ctx, "pl-1"))
	require.ErrorIs(t, s.Pipelines.DeletePipeline(ctx, "pl-1", noticeOf("e-3", plays.TopicPipelineChanged)), apperrs.ErrNotFound)
	_, err = s.Pipelines.GetPipeline(ctx, "pl-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Len(t, outboxTopicsOf(t, s), 1)
}

func TestPipelinesRepo_StartPipelineRun_RefusedWhereItCannotGoOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, s *Store)
		rev   int
		want  error
	}{
		{"the pipeline changed since it was read", func(t *testing.T, s *Store) { savePipeline(t, s, "pl-1", "Ship it") }, 1, plays.ErrPipelineChanged},
		{"the pipeline is gone", func(t *testing.T, s *Store) { require.NoError(t, s.Pipelines.DeletePipeline(t.Context(), "pl-1")) }, 1, plays.ErrPipelineChanged},
		{"attempts are left", func(t *testing.T, s *Store) { pressAttempts(t, s, "at-1", "a", 2, boardAt) }, 1, plays.ErrAttemptsGoing},
		{"another is open on the ticket", func(t *testing.T, s *Store) { startPipeline(t, s, "r-0", "a", boardAt) }, 1, apperrs.ErrConflict},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newBoardStore(t)
			savePipeline(t, s, "pl-1", "Ship")
			c.setup(t, s)
			require.ErrorIs(t, s.Pipelines.StartPipelineRun(t.Context(), newTestPipelineRun("r-1", "a", boardAt), c.rev, noticeOf("e-1", plays.TopicPipelineRunUpdated)), c.want)
			_, err := s.Pipelines.GetPipelineRun(t.Context(), "r-1")
			require.ErrorIs(t, err, apperrs.ErrNotFound)
			assert.Empty(t, outboxTopicsOf(t, s))
		})
	}
}

func TestPipelinesRepo_SavePipelineRun_OnlyFromTheRevisionRead(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	savePipeline(t, s, "pl-1", "Ship")
	run := startPipeline(t, s, "r-1", "a", boardAt)
	got, err := s.Pipelines.GetPipelineRun(ctx, "r-1")
	require.NoError(t, err)
	assert.Equal(t, run, got)
	stale := *got

	to, ended := 0, boardAt.Add(time.Hour)
	run.Step, run.State, run.Reason, run.Note, run.ReadStranger = 1, plays.PipelineCancelled, "alice cancelled it", "totals are off", false
	run.Log, run.EndedAt = []plays.PipelineEntry{{Step: 1, Outcome: "sent_back", By: "bob", Note: "totals are off", To: &to, At: boardAt}}, &ended
	require.NoError(t, s.Pipelines.SavePipelineRun(ctx, run, noticeOf("e-1", plays.TopicPipelineRunUpdated)))
	assert.Equal(t, 2, run.Rev)
	got, err = s.Pipelines.GetPipelineRun(ctx, "r-1")
	require.NoError(t, err)
	assert.Equal(t, run, got)
	require.ErrorIs(t, s.Pipelines.SavePipelineRun(ctx, &stale, noticeOf("e-2", plays.TopicPipelineRunUpdated)), apperrs.ErrConflict)
	assert.Equal(t, 1, stale.Rev)
	assert.Len(t, outboxTopicsOf(t, s), 1)

	_, err = s.Pipelines.NewestPipelineRun(ctx, "b")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	startPipeline(t, s, "r-2", "a", boardAt.Add(2*time.Hour))
	newest, err := s.Pipelines.NewestPipelineRun(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, "r-2", newest.ID)
}

func TestPipelinesRepo_RunningPipelines_SayWhereEachStepStands(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	savePipeline(t, s, "pl-1", "Ship")
	run := startPipeline(t, s, "r-1", "a", boardAt)
	startPipeline(t, s, "r-2", "b", boardAt.Add(time.Hour))
	waiting := startPipeline(t, s, "r-3", "c", boardAt)
	waiting.State = plays.PipelineWaiting
	require.NoError(t, s.Pipelines.SavePipelineRun(ctx, waiting))

	it := newTestQueueItem("q-1", "", "a", "alice", plays.LevelNormal, boardAt)
	run.ItemID = it.ID
	queued, err := s.Pipelines.EnqueuePipelineStep(ctx, run, it, noticeOf("e-1", plays.TopicQueued))
	require.NoError(t, err)
	require.True(t, queued)
	assert.Equal(t, 2, run.Rev)
	stored, err := s.PlayQueue.GetQueueItem(ctx, "q-1")
	require.NoError(t, err)
	assert.Equal(t, "r-1", stored.PipelineRunID)

	tr := newTestTrail("tr-1", boardAt)
	tr.TargetID, tr.State, tr.LastError = "a", plays.TrailFailed, "no space left"
	require.NoError(t, s.PlayTrails.CreateTrail(ctx, tr))
	execSQL(t, s, `UPDATE play_queue SET status = 'started', reason = 'first try', trail_id = 'tr-1';
UPDATE play_trails SET last_error = 'no space left';
UPDATE users SET account_status = 'disabled' WHERE id = 'alice'; UPDATE tickets SET status = 'p1-done' WHERE id = 'b'`)
	execSQL(t, s, `INSERT INTO ticket_merges (ticket_id, into_id, state, created_at, merged_at) VALUES ('far', 'b', 'merged', 1, ?), ('goal', 'a', 'merged', 1, ?)`,
		boardAt.Add(2*time.Hour).Unix(), boardAt.Add(-time.Hour).Unix())

	all, err := s.Pipelines.RunningPipelines(ctx, "")
	require.NoError(t, err)
	require.Len(t, all, 2, "one at a gate is not at a play")
	assert.Equal(t, plays.PipelineAtPlay{Run: run, QueueID: "q-1", QueueStatus: plays.QueueStarted, QueueReason: "first try", TrailID: "tr-1", TrailState: plays.TrailFailed, TrailError: "no space left"}, all[0])
	assert.Equal(t, plays.PipelineAtPlay{Run: all[1].Run, TicketDone: true, MergedSince: true}, all[1])
	one, err := s.Pipelines.RunningPipelines(ctx, "r-2")
	require.NoError(t, err)
	require.Len(t, one, 1)
	assert.Equal(t, "r-2", one[0].Run.ID)
}

func TestPipelinesRepo_EnqueuePipelineStep_WaitsForWhatIsOnTheTicket(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	savePipeline(t, s, "pl-1", "Ship")
	run := startPipeline(t, s, "r-1", "a", boardAt)
	_, err := s.PlayQueue.EnqueueRun(ctx, newTestQueueItem("q-other", "ap-1", "a", "bob", plays.LevelNormal, boardAt))
	require.NoError(t, err)
	was := rowsOf(t, s, []string{"play_queue", "pipeline_runs"})
	note := noticeOf("e-1", plays.TopicQueued)
	queued, err := s.Pipelines.EnqueuePipelineStep(ctx, run, newTestQueueItem("q-1", "", "a", "alice", plays.LevelNormal, boardAt), note)
	require.NoError(t, err)
	assert.False(t, queued)

	execSQL(t, s, `UPDATE play_queue SET status = 'cancelled'`)
	was["play_queue"] = rowsOf(t, s, []string{"play_queue"})["play_queue"]
	run.Rev = 7
	queued, err = s.Pipelines.EnqueuePipelineStep(ctx, run, newTestQueueItem("q-1", "", "a", "alice", plays.LevelNormal, boardAt), note)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the pipeline moved on")
	assert.False(t, queued)
	assert.Equal(t, 7, run.Rev)
	assert.Equal(t, was, rowsOf(t, s, []string{"play_queue", "pipeline_runs"}), "its run is not queued either")
}

func TestPipelinesRepo_ARowThatCannotBeReadIsAnErrorNamingIt(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	savePipeline(t, s, "pl-1", "Ship")
	startPipeline(t, s, "r-1", "a", boardAt)
	readRun := func() error { _, err := s.Pipelines.GetPipelineRun(ctx, "r-1"); return err }
	for _, c := range []struct {
		name, setup, want string
		read              func() error
	}{
		{"a step past the last", `UPDATE pipeline_runs SET step = 2`, "pipeline run r-1 is at step 2 of 2", readRun},
		{"its log", `UPDATE pipeline_runs SET step = 0, log = '{'`, "log of pipeline run r-1", readRun},
		{"its steps", `UPDATE pipeline_runs SET steps = '{'`, "steps of pipeline run r-1", readRun},
		{"among the running", ``, "steps of pipeline run r-1", func() error { _, err := s.Pipelines.RunningPipelines(ctx, ""); return err }},
		{"a pipeline's steps", `UPDATE pipelines SET steps = '{'`, "steps of pipeline pl-1", func() error { _, err := s.Pipelines.ListPipelines(ctx, "ws-1"); return err }},
	} {
		execSQL(t, s, c.setup)
		require.ErrorContains(t, c.read(), c.want, c.name)
	}
}

func TestPipelinesRepo_AStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	savePipeline(t, s, "pl-1", "Ship")
	run := startPipeline(t, s, "r-1", "a", boardAt)
	note := noticeOf("e-1", plays.TopicPipelineRunUpdated)
	save := func(ctx context.Context) error { return s.Pipelines.SavePipelineRun(ctx, run, note) }
	start := func(ctx context.Context) error {
		return s.Pipelines.StartPipelineRun(ctx, newTestPipelineRun("r-2", "b", boardAt), 1, note)
	}
	enqueue := func(ctx context.Context) error {
		queued, err := s.Pipelines.EnqueuePipelineStep(ctx, run, newTestQueueItem("q-1", "", "a", "alice", plays.LevelNormal, boardAt), note)
		assert.False(t, queued)
		return err
	}
	assertNothingLeft(t, s, []string{"pipelines", "pipeline_runs", "play_queue"}, []brokenWrite{
		{"save the pipeline", "INSERT ON outbox", func(ctx context.Context) error {
			return s.Pipelines.SavePipeline(ctx, newTestPipeline("pl-1", "Ship it"), note)
		}},
		{"delete the pipeline", "INSERT ON outbox", func(ctx context.Context) error { return s.Pipelines.DeletePipeline(ctx, "pl-1", note) }},
		{"start", "INSERT ON outbox", start},
		{"save", "UPDATE ON pipeline_runs", save},
		{"save", "INSERT ON outbox", save},
		{"enqueue", "INSERT ON play_queue", enqueue},
		{"enqueue", "UPDATE ON play_queue", enqueue},
		{"enqueue", "INSERT ON outbox", enqueue},
	})
	assert.Equal(t, 1, run.Rev, "a run that was not saved keeps its revision")
}
