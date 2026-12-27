package storage

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
)

type statsRun struct {
	id, targetType, targetID, projectID, computerID string
	state                                           plays.TrailState
	ago, took                                       time.Duration
}

func seedStatsRuns(t *testing.T, s *Store, playID string, runs []statsRun) {
	t.Helper()
	for _, run := range runs {
		tr := newTestTrail(run.id, runsBase.Add(-run.ago))
		tr.PlayID, tr.TargetType, tr.TargetID, tr.ProjectID, tr.ComputerID, tr.State = playID, plays.TargetType(run.targetType), run.targetID, run.projectID, run.computerID, run.state
		if !run.state.Active() {
			end := tr.StartedAt.Add(run.took)
			tr.EndedAt = &end
		}
		require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	}
}

// seedUsage gives a seeded run the count its harness reported, nil for a turn without a complete one.
func seedUsage(t *testing.T, s *Store, id string, usage *harness.TokenUsage) {
	t.Helper()
	tr, err := s.PlayTrails.GetTrail(t.Context(), id)
	require.NoError(t, err)
	tr.Usage, tr.Turns = usage, []plays.TurnUsage{{StartedAt: tr.StartedAt, EndedAt: tr.EndedAt, Usage: usage}}
	require.NoError(t, s.PlayTrails.UpdateTrail(t.Context(), tr))
}

func whole(n int64) *int64 { return &n }

func TestPlaysRepo_RunStats_CountsOutcomesAndMedianPerWindowInScope(t *testing.T) {
	t.Parallel()
	s := newRunsStore(t)
	day := 24 * time.Hour
	seedStatsRuns(t, s, "play-s", []statsRun{
		{"redone", "ticket", "t-1", "p-web", "c-1", plays.TrailDone, 10 * day, 10 * time.Minute},
		{"failed", "ticket", "t-1", "p-web", "c-1", plays.TrailFailed, 10*day - 20*time.Minute, 5 * time.Minute},
		{"kept", "ticket", "t-1", "p-web", "c-1", plays.TrailDone, 2 * day, 30 * time.Minute},
		{"stopped", "doc", "d-1", "p-web", "c-1", plays.TrailInterrupted, day, 2 * time.Minute},
		{"going", "ticket", "t-1", "p-web", "c-1", plays.TrailRunning, time.Hour, 0},
		{"never-reached-a-computer", "ticket", "t-1", "p-web", "", plays.TrailFailed, time.Hour, 0},
		{"elsewhere", "ticket", "t-2", "p-ops", "c-1", plays.TrailDone, 3 * day, time.Hour},
		{"too-old", "ticket", "t-1", "p-web", "c-1", plays.TrailFailed, 40 * day, time.Minute},
		{"before-schedule", "doc", "d-1", "p-web", "c-1", plays.TrailDone, 6 * day, 10 * time.Minute},
		{"scheduled", "doc", "d-1", "p-web", "c-1", plays.TrailDone, 6*day - 4*time.Hour, 10 * time.Minute},
		{"ended-today", "ticket", "t-2", "p-ops", "c-1", plays.TrailDone, 2 * time.Hour, 10 * time.Minute},
	})
	// A scheduled auto play reran the doc four hours later by design, which is no redo.
	_, err := s.db.ExecContext(t.Context(), `
INSERT INTO play_queue (id, workspace_id, project_id, target_type, target_id, play_id, play_label, auto_play_id, run_on, moment, via, priority, status, trail_id, queued_at, not_before)
VALUES ('q-sched', 'ws-1', 'p-web', 'doc', 'd-1', 'play-s', 'Fix with AI', 'ap-sched', 'developer', 'schedule', 'web', 0, 'started', 'scheduled', 1, 1)`)
	require.NoError(t, err)
	seedUsage(t, s, "stopped", nil)
	seedUsage(t, s, "redone", &harness.TokenUsage{InputTokens: 4000, OutputTokens: 1000})
	seedUsage(t, s, "kept", &harness.TokenUsage{InputTokens: 90, OutputTokens: 10})
	seedUsage(t, s, "elsewhere", &harness.TokenUsage{InputTokens: 300, OutputTokens: 100})
	seedUsage(t, s, "too-old", &harness.TokenUsage{InputTokens: 9, OutputTokens: 9})
	tests := []struct {
		name  string
		scope plays.RunScope
		want  plays.RunStats
	}{
		{"every project: a scheduled rerun is no redo, and a done run that ended today is not yet a success", plays.RunScope{ProjectScope: plays.ProjectScope{All: true}}, plays.RunStats{
			Week:  plays.RunWindow{Days: 7, Runs: 7, Succeeded: 4, Stopped: 1, MedianSeconds: whole(600), CountedRuns: 2, TotalTokens: whole(500), MedianTokens: whole(100)},
			Month: plays.RunWindow{Days: 30, Runs: 9, Succeeded: 4, Redone: 1, Failed: 1, Stopped: 1, MedianSeconds: whole(600), CountedRuns: 3, TotalTokens: whole(5500), MedianTokens: whole(400)},
		}},
		{"a hidden doc and project drop their runs", plays.RunScope{ProjectScope: plays.ProjectScope{ProjectIDs: []string{"p-web"}}, Docs: &permissions.DocReach{ProjectIDs: []string{"p-web"}, Denied: []string{"d-1"}}}, plays.RunStats{
			Week:  plays.RunWindow{Days: 7, Runs: 2, Succeeded: 1, MedianSeconds: whole(1800), CountedRuns: 1, TotalTokens: whole(100), MedianTokens: whole(100)},
			Month: plays.RunWindow{Days: 30, Runs: 4, Succeeded: 1, Redone: 1, Failed: 1, MedianSeconds: whole(600), CountedRuns: 2, TotalTokens: whole(5100), MedianTokens: whole(100)},
		}},
		{"no project open: nothing, and no median", plays.RunScope{ProjectScope: plays.ProjectScope{ProjectIDs: []string{}}}, plays.RunStats{
			Week: plays.RunWindow{Days: 7}, Month: plays.RunWindow{Days: 30},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.Plays.RunStats(t.Context(), "play-s", tt.scope, runsBase)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// The stats are one statement over the play's index whatever its number of runs.
func TestPlaysRepo_RunStats_OneStatementOnThePlaysIndex(t *testing.T) {
	t.Parallel()
	read := func(n int) (int64, string, []any) {
		s, st := newCountedStore(t)
		require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-1", "Acme")))
		runs := make([]statsRun, n)
		for i := range runs {
			runs[i] = statsRun{fmt.Sprintf("r-%03d", i), "ticket", fmt.Sprintf("t-%d", i%7), "p-web", "c-1", plays.TrailDone, time.Duration(i) * time.Hour, time.Minute}
		}
		seedStatsRuns(t, s, "play-s", runs)
		st.Reset()
		_, err := s.Plays.RunStats(t.Context(), "play-s", plays.RunScope{ProjectScope: plays.ProjectScope{ProjectIDs: []string{"p-web"}}}, runsBase)
		require.NoError(t, err)
		query, args := st.Last()
		return st.Count(), query, args
	}
	few, _, _ := read(5)
	many, query, args := read(200)
	assert.Equal(t, int64(1), few)
	assert.Equal(t, few, many, "statements at 5 and 200 runs")

	s := newTestStore(t)
	rows, err := s.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query, args...)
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
	assert.Contains(t, plan, "idx_play_trails_play", "the stats read only the play's own recent trails")
	assert.NotContains(t, plan, "SCAN pt", "the stats never scan every trail")
	assert.Contains(t, plan, "idx_play_queue_trail", "a run's auto play is found by its trail")
	assert.NotContains(t, plan, "SCAN q", "the stats never scan the queue")
}
