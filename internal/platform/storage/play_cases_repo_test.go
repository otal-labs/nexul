package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/plays"
)

func newTestCase(id string, opts ...func(*plays.Case)) *plays.Case {
	c := &plays.Case{
		ID: id, PlayID: "play-1", ProjectID: "p-1", TicketID: "a", TicketKey: "WEB-2", Title: "Cart", Check: "make test", BaseCommit: "abc123",
		CreatedBy: "alice", CreatedAt: boardAt, Runs: []plays.CaseRun{},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func inProject(id string) func(*plays.Case) { return func(c *plays.Case) { c.ProjectID = id } }

func savedAt(at time.Time) func(*plays.Case) { return func(c *plays.Case) { c.CreatedAt = at } }

func saveCase(t *testing.T, s *Store, id string, opts ...func(*plays.Case)) {
	t.Helper()
	require.NoError(t, s.PlayCases.SaveCase(t.Context(), newTestCase(id, opts...), time.Time{}))
}

func newTestCaseRun(id, caseID string, version int, state plays.CaseRunState, at time.Time) plays.CaseRun {
	return plays.CaseRun{ID: id, CaseID: caseID, Version: version, PersonID: "alice", Computer: "laptop", StartedFrom: "abc123", Model: "large", State: state, CreatedAt: at}
}

func addCaseRuns(t *testing.T, s *Store, caseID string, runs ...plays.CaseRun) {
	t.Helper()
	require.NoError(t, s.PlayCases.AddRuns(t.Context(), caseID, runs))
}

func caseRunIDs(runs []plays.CaseRun) []string {
	out := []string{}
	for _, r := range runs {
		out = append(out, r.ID)
	}
	return out
}

func caseIDs(cases []plays.Case) []string {
	out := []string{}
	for _, c := range cases {
		out = append(out, c.ID)
	}
	return out
}

func turnOf(runID, computerID string, at time.Time) plays.CaseAgentTurn {
	return plays.CaseAgentTurn{RunID: runID, PersonID: "alice", ComputerID: computerID, SessionID: "session-1", TurnID: "turn-1", OpenedAt: at}
}

func TestPlayCasesRepo_SaveCase_ReadsBackWholeWithTheNewestRunOfTheLastTwoVersions(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	want := newTestCase("case-1", func(c *plays.Case) {
		c.Body, c.TrailID, c.Stranger, c.CustomInstructions, c.ToldByID, c.Inputs = "Totals are off", "tr-1", true, "keep it small", "bob", map[string]string{"env": "staging"}
	})
	require.NoError(t, s.PlayCases.SaveCase(ctx, want, time.Time{}, noticeOf("e-1", plays.TopicCaseChanged)))
	got, err := s.PlayCases.GetCase(ctx, "case-1")
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, []string{plays.TopicCaseChanged}, outboxTopicsOf(t, s))

	for i, version := range []int{1, 2, 2, 3} {
		addCaseRuns(t, s, "case-1", newTestCaseRun(fmt.Sprintf("run-%d", i+1), "case-1", version, plays.CaseRunPassed, boardAt.Add(time.Duration(i)*time.Hour)))
	}
	got, err = s.PlayCases.GetCase(ctx, "case-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"run-3", "run-4"}, caseRunIDs(got.Runs))
	_, err = s.PlayCases.GetCase(ctx, "no-case")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	execSQL(t, s, `UPDATE play_cases SET inputs = '{'`)
	_, err = s.PlayCases.GetCase(ctx, "case-1")
	require.ErrorContains(t, err, "inputs of case case-1")
}

func TestPlayCasesRepo_SaveCase_DropsOnlyTheCasesArchivedLongAgo(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	for id, archived := range map[string]time.Time{"case-old": boardAt.AddDate(-2, 0, 0), "case-recent": boardAt.AddDate(0, -1, 0)} {
		saveCase(t, s, id)
		require.NoError(t, s.PlayCases.SetArchived(ctx, id, &archived))
	}
	saveCase(t, s, "case-live", savedAt(boardAt.AddDate(-3, 0, 0)))
	require.NoError(t, s.PlayCases.SaveCase(ctx, newTestCase("case-new"), boardAt.AddDate(-1, 0, 0)))
	for id, want := range map[string]error{"case-old": apperrs.ErrNotFound, "case-recent": nil, "case-live": nil, "case-new": nil} {
		_, err := s.PlayCases.GetCase(ctx, id)
		assert.ErrorIs(t, err, want, id)
	}
}

func TestPlayCasesRepo_APlayKeepsNoMoreThanItsMostLiveCases(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	execSQL(t, s, `WITH RECURSIVE n(i) AS (SELECT 1 UNION SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO play_cases (id, play_id, project_id, ticket_id, trail_id, ticket_key, title, body, check_command, created_by, created_at)
SELECT 'case-' || i, 'play-1', 'p-1', 'a', '', 'WEB-2', 'Cart', '', 'make test', 'alice', i FROM n`, plays.MaxCases)
	require.ErrorIs(t, s.PlayCases.SaveCase(ctx, newTestCase("one-more"), time.Time{}, noticeOf("e-1", plays.TopicCaseChanged)), apperrs.ErrConflict)
	saveCase(t, s, "other-play", func(c *plays.Case) { c.PlayID = "play-2" })

	require.NoError(t, s.PlayCases.SetArchived(ctx, "case-1", &boardAt))
	saveCase(t, s, "one-more")
	require.ErrorIs(t, s.PlayCases.SetArchived(ctx, "case-1", nil, noticeOf("e-2", plays.TopicCaseChanged)), apperrs.ErrConflict, "restoring counts too")
	got, err := s.PlayCases.GetCase(ctx, "case-1")
	require.NoError(t, err)
	assert.Equal(t, &boardAt, got.ArchivedAt)
	assert.Empty(t, outboxTopicsOf(t, s))
	require.NoError(t, s.PlayCases.DeleteCase(ctx, "case-2"))
	require.NoError(t, s.PlayCases.SetArchived(ctx, "case-1", nil))
	require.ErrorIs(t, s.PlayCases.SaveCase(ctx, newTestCase("other-play"), time.Time{}), apperrs.ErrConflict)
}

func TestPlayCasesRepo_ListCases_PagesThoseTheViewerMayRead(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	saveCase(t, s, "case-1")
	saveCase(t, s, "case-2", savedAt(boardAt.Add(time.Hour)))
	saveCase(t, s, "case-3", savedAt(boardAt.Add(2*time.Hour)), inProject("p-2"))
	saveCase(t, s, "case-gone")
	require.NoError(t, s.PlayCases.SetArchived(ctx, "case-gone", &boardAt))
	addCaseRuns(t, s, "case-1", newTestCaseRun("run-1", "case-1", 1, plays.CaseRunPassed, boardAt))
	addCaseRuns(t, s, "case-3", newTestCaseRun("run-3", "case-3", 1, plays.CaseRunFailed, boardAt))
	page := func(limit, offset int) paging.Window { return paging.Window{Limit: limit, Offset: offset} }
	everyone := plays.ProjectScope{All: true}
	for _, c := range []struct {
		name     string
		playID   string
		archived bool
		scope    plays.ProjectScope
		page     paging.Window
		want     []string
		total    int
	}{
		{"every project, newest first", "play-1", false, everyone, page(10, 0), []string{"case-3", "case-2", "case-1"}, 3},
		{"the second page", "play-1", false, everyone, page(2, 2), []string{"case-1"}, 3},
		{"one project", "play-1", false, plays.ProjectScope{ProjectIDs: []string{"p-1"}}, page(10, 0), []string{"case-2", "case-1"}, 2},
		{"no project", "play-1", false, plays.ProjectScope{}, page(10, 0), []string{}, 0},
		{"the archived", "play-1", true, everyone, page(10, 0), []string{"case-gone"}, 1},
		{"another play", "play-2", false, everyone, page(10, 0), []string{}, 0},
	} {
		got, total, err := s.PlayCases.ListCases(ctx, c.playID, c.archived, c.scope, c.page)
		require.NoError(t, err)
		assert.Equal(t, c.want, caseIDs(got), c.name)
		assert.Equal(t, c.total, total, c.name)
		for _, listed := range got {
			for _, run := range listed.Runs {
				assert.Equal(t, listed.ID, run.CaseID, c.name)
			}
		}
	}
	got, _, err := s.PlayCases.ListCases(ctx, "play-1", false, everyone, page(1, 0))
	require.NoError(t, err)
	assert.Equal(t, []string{"run-3"}, caseRunIDs(got[0].Runs))
}

func TestPlayCasesRepo_AddRuns_OneAtATimeAndOnlyTheNewestKept(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	saveCase(t, s, "case-1")
	addCaseRuns(t, s, "case-1", newTestCaseRun("run-00", "case-1", 1, plays.CaseRunQueued, boardAt))
	next := []plays.CaseRun{newTestCaseRun("run-next", "case-1", 1, plays.CaseRunQueued, boardAt)}
	require.ErrorIs(t, s.PlayCases.AddRuns(ctx, "case-1", next), apperrs.ErrConflict, "it is running already")

	require.NoError(t, s.PlayCases.OpenTurn(ctx, turnOf("run-00", "c-laptop", boardAt)))
	first := newTestCaseRun("run-00", "case-1", 1, plays.CaseRunFailed, boardAt)
	exit, started, ended := 2, boardAt.Add(time.Minute), boardAt.Add(2*time.Minute)
	first.ExitCode, first.Output, first.StartedAt, first.EndedAt = &exit, "1 test failed", &started, &ended
	require.NoError(t, s.PlayCases.SaveRun(ctx, first, noticeOf("e-1", plays.TopicCaseChanged)))
	got, err := s.PlayCases.GetRun(ctx, "run-00")
	require.NoError(t, err)
	assert.Equal(t, &first, got)
	require.ErrorIs(t, s.PlayCases.AddRuns(ctx, "case-1", next), apperrs.ErrConflict, "its agent may still be going")
	require.NoError(t, s.PlayCases.CloseTurn(ctx, "run-00"))

	for i := range plays.KeptCaseRuns {
		addCaseRuns(t, s, "case-1", newTestCaseRun(fmt.Sprintf("run-%02d", i+1), "case-1", 1, plays.CaseRunPassed, boardAt.Add(time.Duration(i+1)*time.Hour)))
	}
	_, err = s.PlayCases.GetRun(ctx, "run-00")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the oldest made room")
	_, err = s.PlayCases.GetRun(ctx, "run-01")
	require.NoError(t, err)
}

func TestPlayCasesRepo_WhatIsGoneIsNotFound(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	saveCase(t, s, "case-1")
	addCaseRuns(t, s, "case-1", newTestCaseRun("run-1", "case-1", 1, plays.CaseRunRunning, boardAt))
	require.NoError(t, s.PlayCases.OpenTurn(ctx, turnOf("run-1", "c-laptop", boardAt)))
	require.NoError(t, s.PlayCases.DeleteCase(ctx, "case-1", noticeOf("e-1", plays.TopicCaseChanged)))

	note := noticeOf("e-2", plays.TopicCaseChanged)
	require.ErrorIs(t, s.PlayCases.DeleteCase(ctx, "case-1", note), apperrs.ErrNotFound)
	require.ErrorIs(t, s.PlayCases.SaveRun(ctx, newTestCaseRun("run-1", "case-1", 1, plays.CaseRunPassed, boardAt), note), apperrs.ErrNotFound)
	require.ErrorIs(t, s.PlayCases.OpenTurn(ctx, turnOf("run-1", "c-laptop", boardAt)), apperrs.ErrNotFound)
	require.ErrorIs(t, s.PlayCases.AddRuns(ctx, "case-1", nil, note), apperrs.ErrConflict, "its agent is still on record")
	assert.Len(t, outboxTopicsOf(t, s), 1)
	turns, err := s.PlayCases.Turns(ctx, "")
	require.NoError(t, err)
	assert.Len(t, turns, 1, "what it takes to stop the agent outlives the case")
}

func TestPlayCasesRepo_Turns_OfOneComputerOrOfAll(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	saveCase(t, s, "case-1")
	addCaseRuns(t, s, "case-1", newTestCaseRun("run-1", "case-1", 1, plays.CaseRunRunning, boardAt), newTestCaseRun("run-2", "case-1", 2, plays.CaseRunRunning, boardAt))
	require.NoError(t, s.PlayCases.OpenTurn(ctx, turnOf("run-1", "c-laptop", boardAt)))
	require.NoError(t, s.PlayCases.OpenTurn(ctx, turnOf("run-2", "c-desk", boardAt.Add(time.Minute))))
	again := turnOf("run-1", "c-laptop", boardAt.Add(time.Hour))
	again.TurnID = "turn-2"
	require.NoError(t, s.PlayCases.OpenTurn(ctx, again))

	for computer, want := range map[string][]string{"": {"run-1 turn-2", "run-2 turn-1"}, "c-desk": {"run-2 turn-1"}, "c-none": {}} {
		turns, err := s.PlayCases.Turns(ctx, computer)
		require.NoError(t, err)
		got := []string{}
		for _, turn := range turns {
			assert.Equal(t, "case-1", turn.CaseID)
			got = append(got, turn.RunID+" "+turn.TurnID)
		}
		assert.Equal(t, want, got, computer)
	}
}

func TestPlayCasesRepo_MarkStopping_OnlyARunAtWork(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	saveCase(t, s, "case-1")
	addCaseRuns(t, s, "case-1", newTestCaseRun("at-work", "case-1", 1, plays.CaseRunRunning, boardAt), newTestCaseRun("over", "case-1", 2, plays.CaseRunPassed, boardAt))
	for id, want := range map[string]plays.CaseRun{
		"at-work": {State: plays.CaseRunStopping, Error: "alice stopped it"},
		"over":    {State: plays.CaseRunPassed},
	} {
		require.NoError(t, s.PlayCases.MarkStopping(ctx, id, "alice stopped it"))
		got, err := s.PlayCases.GetRun(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, want, plays.CaseRun{State: got.State, Error: got.Error}, id)
	}
}

func TestPlayCasesRepo_AfterRestart_EndsTheRunsWhoseAgentIsOver(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	ctx := t.Context()
	saveCase(t, s, "case-1")
	addCaseRuns(t, s, "case-1", newTestCaseRun("waiting", "case-1", 1, plays.CaseRunQueued, boardAt),
		newTestCaseRun("agent-going", "case-1", 2, plays.CaseRunRunning, boardAt), newTestCaseRun("over", "case-1", 3, plays.CaseRunPassed, boardAt))
	require.NoError(t, s.PlayCases.OpenTurn(ctx, turnOf("agent-going", "c-laptop", boardAt)))
	at := boardAt.Add(time.Hour)
	require.NoError(t, s.PlayCases.AfterRestart(ctx, "the server restarted", "stopping it", at))
	for id, want := range map[string]plays.CaseRun{
		"waiting":     {State: plays.CaseRunError, Error: "the server restarted", EndedAt: &at},
		"agent-going": {State: plays.CaseRunStopping, Error: "stopping it"},
		"over":        {State: plays.CaseRunPassed},
	} {
		got, err := s.PlayCases.GetRun(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, want, plays.CaseRun{State: got.State, Error: got.Error, EndedAt: got.EndedAt}, id)
	}
}

func TestPlayCasesRepo_AStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newBoardStore(t)
	saveCase(t, s, "case-1")
	saveCase(t, s, "case-old")
	require.NoError(t, s.PlayCases.SetArchived(t.Context(), "case-old", &boardAt))
	saveCase(t, s, "case-busy")
	addCaseRuns(t, s, "case-busy", newTestCaseRun("run-1", "case-busy", 1, plays.CaseRunRunning, boardAt))
	saveCase(t, s, "case-waiting")
	addCaseRuns(t, s, "case-waiting", newTestCaseRun("run-2", "case-waiting", 1, plays.CaseRunQueued, boardAt))
	saveCase(t, s, "case-full")
	for i := range plays.KeptCaseRuns {
		addCaseRuns(t, s, "case-full", newTestCaseRun(fmt.Sprintf("full-%02d", i), "case-full", 1, plays.CaseRunPassed, boardAt.Add(time.Duration(i)*time.Hour)))
	}
	require.NoError(t, s.PlayCases.OpenTurn(t.Context(), turnOf("run-1", "c-laptop", boardAt)))
	note := noticeOf("e-1", plays.TopicCaseChanged)
	save := func(ctx context.Context) error {
		return s.PlayCases.SaveCase(ctx, newTestCase("case-2"), boardAt.Add(time.Hour), note)
	}
	add := func(ctx context.Context) error {
		return s.PlayCases.AddRuns(ctx, "case-full", []plays.CaseRun{newTestCaseRun("run-9", "case-full", 1, plays.CaseRunQueued, boardAt.AddDate(1, 0, 0))}, note)
	}
	assertNothingLeft(t, s, []string{"play_cases", "play_case_runs", "play_case_turns"}, []brokenWrite{
		{"save", "DELETE ON play_cases", save},
		{"save", "INSERT ON play_cases", save},
		{"save", "INSERT ON outbox", save},
		{"archive", "UPDATE ON play_cases", func(ctx context.Context) error { return s.PlayCases.SetArchived(ctx, "case-1", &boardAt, note) }},
		{"add runs", "INSERT ON play_case_runs", add},
		{"add runs", "DELETE ON play_case_runs", add},
		{"add runs", "INSERT ON outbox", add},
		{"stop", "UPDATE ON play_case_runs", func(ctx context.Context) error {
			return s.PlayCases.MarkStopping(ctx, "run-1", "alice stopped it", note)
		}},
		{"close the turn", "DELETE ON play_case_turns", func(ctx context.Context) error { return s.PlayCases.CloseTurn(ctx, "run-1") }},
		{"restart, once its first step is done", "UPDATE OF ended_at ON play_case_runs", func(ctx context.Context) error {
			return s.PlayCases.AfterRestart(ctx, "the server restarted", "stopping it", boardAt)
		}},
	})
}
