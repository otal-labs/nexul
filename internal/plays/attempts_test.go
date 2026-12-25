package plays_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
)

// attemptRig is one ticket of the project on real SQLite, and a play that may build it.
type attemptRig struct {
	*rig
	db   *sql.DB
	fix  *plays.Play
	host *plays.GitHost
}

func newAttemptRig(t *testing.T) *attemptRig {
	t.Helper()
	db := migrated.DB(t)
	a := &attemptRig{rig: newRig(t, storage.New(db, []byte("0123456789abcdef0123456789abcdef"))), db: db}
	a.insertTicket(t)
	a.host = a.SetAttempts(a.store.Attempts)
	a.fix = a.play(t, "Fix it")
	return a
}

func (a *attemptRig) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := a.db.ExecContext(t.Context(), q, args...)
	require.NoError(t, err)
}

func (a *attemptRig) insertTicket(t *testing.T) {
	t.Helper()
	a.exec(t, `INSERT INTO tickets (id, title, body, status, developer, project_id, created_at, updated_at) VALUES ('t-1', 't-1', '', 'open', '', ?, 1, 1)`, project)
	a.ticket("t-1")
}

func (a *attemptRig) ask(t *testing.T, n int) *plays.Attempts {
	t.Helper()
	out, err := a.Runner.RunAttempts(as(t.Context(), dev), a.input(), n)
	require.NoError(t, err)
	return out
}

func (a *attemptRig) input() plays.RunInput {
	return plays.RunInput{PlayID: a.fix.ID, TargetType: plays.TargetTicket, TargetID: "t-1", Via: plays.ViaWeb, CustomInstructions: "Keep it small.", Provider: "codex", Model: "big"}
}

// one is the ticket's only press as dev reads it.
func (a *attemptRig) one(t *testing.T) *plays.Attempts {
	t.Helper()
	list, err := a.Runner.ListAttempts(as(t.Context(), dev), "t-1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	return list[0]
}

func states(a *plays.Attempts) []string {
	out := []string{}
	for _, at := range a.Attempts {
		out = append(out, at.State)
	}
	return out
}

// next ends the going attempt and lets the dispatcher start the one after it.
func (a *attemptRig) next(t *testing.T) {
	t.Helper()
	a.endRuns(t, "t-1")
	a.dispatch(t)
}

func TestRunAttempts_RefusesWhatItCannotCompare(t *testing.T) {
	a := newAttemptRig(t)
	readOnly := a.play(t, "Read it")
	readOnly.Toolset = mcptool.ToolsetReadOnly
	require.NoError(t, a.store.Plays.Update(t.Context(), readOnly, plays.Revision{}))
	for _, tt := range []struct {
		name string
		ctx  context.Context
		edit func(*plays.RunInput)
		n    int
		want error
	}{
		{"none", as(t.Context(), dev), nil, 0, apperrs.ErrInvalid},
		{"one is a run", as(t.Context(), dev), nil, 1, apperrs.ErrInvalid},
		{"more than three", as(t.Context(), dev), nil, 4, apperrs.ErrInvalid},
		{"a doc", as(t.Context(), dev), func(in *plays.RunInput) { in.TargetType = plays.TargetDoc }, 2, apperrs.ErrInvalid},
		{"an input the play does not have", as(t.Context(), dev), func(in *plays.RunInput) { in.Inputs = map[string]any{"branch": "main"} }, 2, apperrs.ErrInvalid},
		{"a play that opens no pull request", as(t.Context(), dev), func(in *plays.RunInput) { in.PlayID = readOnly.ID }, 2, apperrs.ErrInvalid},
		{"nobody signed in", t.Context(), nil, 2, apperrs.ErrUnauthorized},
		{"an automation", asAutomation(t.Context(), dev), nil, 2, apperrs.ErrForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := a.input()
			if tt.edit != nil {
				tt.edit(&in)
			}
			_, err := a.Runner.RunAttempts(tt.ctx, in, tt.n)
			require.ErrorIs(t, err, tt.want)
		})
	}
	a.Exclude(dev, a.fix.ID)
	_, err := a.Runner.RunAttempts(as(t.Context(), dev), a.input(), 2)
	require.Error(t, err, "someone who may not run the play")
	assert.Empty(t, a.queued(t, "t-1"))
}

func TestRunAttempts_OneAfterAnotherEachOnItsOwn(t *testing.T) {
	a := newAttemptRig(t)
	asked := a.ask(t, 3)
	assert.Equal(t, []string{"queued", "", ""}, states(asked))
	_, err := a.Runner.RunAttempts(as(t.Context(), dev), a.input(), 2)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a second press while the first goes on")

	branches := map[string]bool{}
	for n := 1; n <= 3; n++ {
		a.next(t)
		going := a.activeOn(t, "t-1")
		require.Len(t, going, 1, "attempt %d runs alone", n)
		assert.Equal(t, []any{n, dev, "Keep it small.", "codex", "big", true}, []any{going[0].Attempt, going[0].StarterID, going[0].CustomInstructions, a.LastChoice().Provider, a.LastChoice().Model, going[0].Worktree})
		require.Eventually(t, func() bool { return a.LastTurn().TurnID == going[0].ID }, 5*time.Second, time.Millisecond)
		assert.True(t, a.LastTurn().NewThread, "it never goes on where the one before it stopped")
		at := a.one(t).Attempts[n-1]
		blocks := a.LastTurn().Play.Blocks
		assert.Contains(t, blocks[len(blocks)-1], "`"+at.Branch+"`")
		assert.NotContains(t, blocks[len(blocks)-1], "attempt "+string(rune('0'+n)))
		branches[at.Branch] = true
	}
	assert.Len(t, branches, 3)

	a.next(t)
	assert.Empty(t, a.activeOn(t, "t-1"), "no fourth")
	assert.Equal(t, []string{"done", "done", "done"}, states(a.one(t)))
}

func TestRunAttempts_NoMoreStartOnceOneIsStoppedOrCancelled(t *testing.T) {
	t.Run("stopped", func(t *testing.T) {
		a := newAttemptRig(t)
		a.ask(t, 3)
		a.dispatch(t)
		trail := a.activeOn(t, "t-1")[0]
		trail.State = plays.TrailInterrupted
		require.NoError(t, a.store.PlayTrails.UpdateTrail(t.Context(), trail))

		a.dispatch(t)

		assert.Equal(t, []string{"interrupted", "", ""}, states(a.one(t)))
		assert.False(t, a.one(t).Open, "nothing else would wait for it for ever, though what stopped it told nobody")
	})
	t.Run("cancelled", func(t *testing.T) {
		a := newAttemptRig(t)
		a.ask(t, 3)
		_, err := a.Runner.CancelQueued(as(t.Context(), dev), a.only(t, "t-1").ID)
		require.NoError(t, err)

		a.dispatch(t)

		assert.Equal(t, []string{"cancelled", "", ""}, states(a.one(t)))
	})
}

func TestKeepAttempt_ArchivesTheRestAndClosesTheirPullRequests(t *testing.T) {
	a := newAttemptRig(t)
	asked := a.ask(t, 3)
	a.dispatch(t)
	a.next(t)
	first, second := a.one(t).Attempts[0], a.one(t).Attempts[1]
	a.host.Branches = map[int]string{1: first.Branch, 2: second.Branch, 3: "somebody-elses", 4: asked.Attempts[2].Branch + "9"}

	_, err := a.Runner.KeepAttempt(person(t.Context(), dev), asked.ID, second.TrailID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "it still runs")
	_, err = a.Runner.KeepAttempt(person(t.Context(), dev), asked.ID, "tr-of-another-ticket")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = a.Runner.KeepAttempt(person(t.Context(), tester), asked.ID, first.TrailID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "only whoever pressed")
	assert.Empty(t, a.host.Shut())
	a.Unread(errors.New("disk I/O error"))
	_, err = a.Runner.KeepAttempt(person(t.Context(), dev), asked.ID, second.TrailID)
	require.ErrorContains(t, err, "disk I/O error", "not that the attempts are gone")
	a.Unread(nil)

	a.endRuns(t, "t-1")
	kept, err := a.Runner.KeepAttempt(person(t.Context(), dev), asked.ID, second.TrailID)
	require.NoError(t, err)
	assert.Equal(t, second.TrailID, kept.KeptTrailID)
	assert.Equal(t, []bool{true, false, false}, []bool{kept.Attempts[0].Archived, kept.Attempts[1].Archived, kept.Attempts[2].Archived})
	assert.Equal(t, []int{1}, a.host.Shut(), "the kept one's, and any on a branch that is no attempt's, stay open")
	a.dispatch(t)
	assert.Empty(t, a.activeOn(t, "t-1"), "the third never starts")
	listed, err := a.Runner.ListTrails(as(t.Context(), dev), plays.TargetTicket, "t-1", "")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, second.TrailID, listed[0].ID)
	_, err = a.Runner.KeepAttempt(person(t.Context(), dev), asked.ID, first.TrailID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "one is kept already")

	back, err := a.Runner.UnkeepAttempt(person(t.Context(), dev), asked.ID)
	require.NoError(t, err)
	assert.Empty(t, back.KeptTrailID)
	assert.Empty(t, a.host.Shut())
	listed, err = a.Runner.ListTrails(as(t.Context(), dev), plays.TargetTicket, "t-1", "")
	require.NoError(t, err)
	assert.Len(t, listed, 2)
	a.dispatch(t)
	assert.Empty(t, a.activeOn(t, "t-1"), "taking it back starts nothing")
	assert.False(t, back.Open)
	_, err = a.Runner.UnkeepAttempt(person(t.Context(), dev), asked.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
}

// ended is three attempts that all ended, each with an open pull request of its number.
func (a *attemptRig) ended(t *testing.T) *plays.Attempts {
	t.Helper()
	a.ask(t, 3)
	a.dispatch(t)
	a.next(t)
	a.next(t)
	a.endRuns(t, "t-1")
	for _, at := range a.one(t).Attempts {
		a.host.Branches[at.Number] = at.Branch
	}
	return a.one(t)
}

func (a *attemptRig) keep(t *testing.T, press *plays.Attempts, n int) *plays.Attempts {
	t.Helper()
	out, err := a.Runner.KeepAttempt(person(t.Context(), dev), press.ID, press.Attempts[n-1].TrailID)
	require.NoError(t, err)
	return out
}

func (a *attemptRig) takeBack(t *testing.T, press *plays.Attempts) *plays.Attempts {
	t.Helper()
	out, err := a.Runner.UnkeepAttempt(person(t.Context(), dev), press.ID)
	require.NoError(t, err)
	return out
}

func TestKeepAttempt_AnAnswerThatNeverCameIsLookedUp(t *testing.T) {
	lost := errors.New("context deadline exceeded")
	t.Run("it closed after all", func(t *testing.T) {
		a := newAttemptRig(t)
		press := a.ended(t)
		a.host.After = func(int, bool) error { return lost }

		assert.Empty(t, a.keep(t, press, 3).Notice)
		assert.Equal(t, []int{1, 2}, a.host.Shut())
		assert.Empty(t, a.takeBack(t, press).Notice)
		assert.Empty(t, a.host.Shut())
	})
	t.Run("it is still open", func(t *testing.T) {
		a := newAttemptRig(t)
		press := a.ended(t)
		a.host.Before = func(number int, _ bool) error {
			if number == 1 {
				return errors.New("resource not accessible by integration")
			}
			return nil
		}

		assert.Equal(t, "acme/shop#1 is still open; close it on the git host", a.keep(t, press, 3).Notice)
		assert.Equal(t, []int{2}, a.host.Shut())
	})
	t.Run("nobody can tell", func(t *testing.T) {
		a := newAttemptRig(t)
		press := a.ended(t)
		a.host.After = func(int, bool) error { a.host.Unread = lost; return lost }

		assert.Equal(t, "nobody knows whether acme/shop#1 closed; look at it on the git host; nobody knows whether acme/shop#2 closed; look at it on the git host", a.keep(t, press, 3).Notice)
		a.host.After, a.host.Unread = nil, nil
		a.takeBack(t, press)
		assert.Empty(t, a.host.Shut(), "take back opens what may have closed")
	})
}

func TestKeepAttempt_CutOffHalfway_TakeBackStillOpensWhatClosed(t *testing.T) {
	a := newAttemptRig(t)
	press := a.ended(t)
	a.host.After = func(int, bool) error { panic("the server stopped") }
	assert.Panics(t, func() { a.keep(t, press, 3) })
	require.Equal(t, []int{1}, a.host.Shut())
	a.host.After = nil

	a.takeBack(t, press)

	assert.Empty(t, a.host.Shut())
}

func TestKeepAttempt_TakenBackFromAnotherTabMeanwhile_LeavesNothingClosed(t *testing.T) {
	for name, hook := range map[string]func(*plays.GitHost, func()){
		"before one closes": func(h *plays.GitHost, back func()) {
			h.Before = func(int, bool) error { h.Before = nil; back(); return nil }
		},
		"after one closed": func(h *plays.GitHost, back func()) {
			h.After = func(int, bool) error { h.After = nil; back(); return nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAttemptRig(t)
			press := a.ended(t)
			hook(a.host, func() { a.takeBack(t, press) })

			got := a.keep(t, press, 3)

			assert.Empty(t, a.host.Shut())
			assert.Empty(t, got.KeptTrailID)
			assert.Empty(t, a.one(t).KeptTrailID)
		})
	}
}

func TestUnkeepAttempt_OpensOnlyWhatTheLastKeepClosed(t *testing.T) {
	a := newAttemptRig(t)
	press := a.ended(t)
	a.keep(t, press, 3)
	a.host.Before = func(int, bool) error { return errors.New("resource not accessible by integration") }
	assert.Equal(t, "acme/shop#1 could not be opened again; open it on the git host; acme/shop#2 could not be opened again; open it on the git host", a.takeBack(t, press).Notice)
	a.host.Before = nil

	a.keep(t, press, 3)
	a.takeBack(t, press)

	assert.Equal(t, []int{1, 2}, a.host.Shut(), "the second keep closed none, so it opens none: a person may have closed them since")
}

func TestListAttempts_ReadsTheTicketsRunsRights(t *testing.T) {
	a := newAttemptRig(t)
	a.ask(t, 2)
	a.Hide(tester, a.fix.ID)
	hidden, err := a.Runner.ListAttempts(as(t.Context(), tester), "t-1")
	require.NoError(t, err)
	assert.Empty(t, hidden, "a play they can't see")

	a.HideProject(tester, project)
	_, err = a.Runner.ListAttempts(as(t.Context(), tester), "t-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = a.Runner.KeepAttempt(person(t.Context(), tester), a.one(t).ID, "x")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// secondStarting runs the first of three attempts to its end and has the second start, calling during while it picks a computer.
func (a *attemptRig) secondStarting(t *testing.T, during func(first plays.Attempt)) {
	t.Helper()
	a.ask(t, 3)
	a.dispatch(t)
	a.endRuns(t, "t-1")
	first := a.one(t).Attempts[0]
	a.OnNextResolve(func() { during(first) })
	a.dispatch(t)
}

func TestKeepAttempt_WhileTheNextOnePicksAComputer_NeverLetsItRun(t *testing.T) {
	a := newAttemptRig(t)
	a.secondStarting(t, func(first plays.Attempt) {
		kept, err := a.Runner.KeepAttempt(person(t.Context(), dev), a.one(t).ID, first.TrailID)
		require.NoError(t, err)
		assert.Empty(t, kept.Notice)
	})

	assert.Empty(t, a.activeOn(t, "t-1"))
	a.dispatch(t)
	assert.Equal(t, []string{"done", "skipped", ""}, states(a.one(t)))
	assert.Equal(t, "another attempt was kept", a.one(t).Attempts[1].Reason)
}

func TestAttempts_ADoneTicketStartsNoMore(t *testing.T) {
	for name, done := range map[string]string{"in a done column": `UPDATE tickets SET status = 'done'`, "finished by a merge": `UPDATE tickets SET finished_at = 5`} {
		t.Run(name+", between two", func(t *testing.T) {
			a := newAttemptRig(t)
			a.ask(t, 3)
			a.dispatch(t)
			a.exec(t, done)
			a.next(t)

			assert.Equal(t, []string{"done", "", ""}, states(a.one(t)))
			assert.False(t, a.one(t).Open)
			a.exec(t, `UPDATE tickets SET status = 'open', finished_at = NULL`)
			a.dispatch(t)
			assert.Empty(t, a.activeOn(t, "t-1"), "opening the ticket again does not bring a run from before back")
		})
		t.Run(name+", while one waits", func(t *testing.T) {
			a := newAttemptRig(t)
			a.ask(t, 3)
			a.exec(t, done)
			a.dispatch(t)

			assert.Equal(t, []string{"skipped", "", ""}, states(a.one(t)))
		})
		t.Run(name+", while one picks a computer", func(t *testing.T) {
			a := newAttemptRig(t)
			a.secondStarting(t, func(plays.Attempt) { a.exec(t, done) })

			assert.Equal(t, []string{"done", "skipped", ""}, states(a.one(t)))
		})
		t.Run(name+", at the press", func(t *testing.T) {
			a := newAttemptRig(t)
			a.exec(t, done)
			_, err := a.Runner.RunAttempts(as(t.Context(), dev), a.input(), 2)
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.Empty(t, a.queued(t, "t-1"))
		})
	}
}

func TestAttempts_NoGoalPieceStartsBetweenTwo(t *testing.T) {
	g := newGoalRig(t, map[string]string{"piece": dev})
	g.SetAttempts(g.store.Attempts)
	_, err := g.Runner.RunAttempts(as(t.Context(), dev), plays.RunInput{PlayID: g.fix.ID, TargetType: plays.TargetTicket, TargetID: "piece", Via: plays.ViaWeb}, 2)
	require.NoError(t, err)
	g.dispatch(t)
	g.clock = g.clock.Add(time.Minute)
	g.approve(t, dev, 5, false)

	g.endRuns(t, "piece")
	_, err = g.Runner.AgreeToPiece(person(t.Context(), dev), "goal", "piece")
	require.NoError(t, err)
	due, err := g.store.Goals.Due(t.Context())
	require.NoError(t, err)
	require.Len(t, due, 1, "the goal means to run it now")
	g.dispatch(t)

	going := g.activeOn(t, "piece")
	require.Len(t, going, 1)
	assert.Equal(t, 2, going[0].Attempt, "the second attempt has the ticket, not the goal's run of the piece")
}

func TestAttempts_AndAPipelineAreNeverOpenOnOneTicketTogether(t *testing.T) {
	p := newPipelineRig(t)
	p.SetAttempts(p.store.Attempts)
	press := func() (*plays.Attempts, error) {
		return p.Runner.RunAttempts(as(t.Context(), dev), plays.RunInput{PlayID: p.build.ID, TargetType: plays.TargetTicket, TargetID: "t-1", Via: plays.ViaWeb}, 2)
	}
	start := func() error {
		_, err := p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", p.pipeline.Rev)
		return err
	}
	_, err := press()
	require.NoError(t, err)
	p.dispatch(t)
	require.ErrorIs(t, start(), plays.ErrAttemptsGoing)
	p.finish(t, plays.TrailDone, "")
	require.NoError(t, start(), "the last attempt has the ticket, so nothing can come between")
	assert.Equal(t, "Build as "+dev, p.going(t))

	p.finish(t, plays.TrailDone, "")
	assert.Equal(t, "Plan as "+dev, p.going(t))
	p.finish(t, plays.TrailDone, "")
	_, err = press()
	require.ErrorIs(t, err, plays.ErrAttemptsInPipeline, "it waits at a gate with nothing going")
}

func TestAttempts_NoAssignedPlayGetsBetweenTwo(t *testing.T) {
	a := newAttemptRig(t)
	other := a.play(t, "Tidy it")
	a.ask(t, 2)
	a.dispatch(t)
	a.endRuns(t, "t-1")

	_, err := a.Runner.AssignPlay(as(t.Context(), tester), other.ID, "t-1", plays.ViaWeb)

	require.ErrorIs(t, err, plays.ErrAttemptsGoing)
}

func TestListAttempts_AsksTheGitHostOnceAndOnlyWhileThereIsSomethingToCompare(t *testing.T) {
	a := newAttemptRig(t)
	a.ask(t, 3)
	a.one(t)
	assert.Zero(t, a.host.Reads, "no run has started, so none opened a pull request")
	a.dispatch(t)
	a.next(t)
	a.next(t)
	a.endRuns(t, "t-1")
	press := a.one(t)
	assert.Equal(t, 1, a.host.Reads)
	a.host.Branches[1] = press.Attempts[0].Branch
	assert.Equal(t, &plays.AttemptPR{Owner: "acme", Repo: "shop", Number: 1}, a.one(t).Attempts[0].PullRequest)

	a.keep(t, press, 1)
	a.host.Reads = 0
	a.one(t)
	assert.Zero(t, a.host.Reads)
}

// opens has the attempt going hear its harness thread, as its prompt goes out there: a run saves what it holds itself, so a
// thread written into its row alone would be lost as it ends.
func (a *attemptRig) opens(t *testing.T, n int, session string) {
	t.Helper()
	trail := a.one(t).Attempts[n-1].TrailID
	require.Eventually(t, func() bool { return a.LastTurn().TurnID == trail }, time.Minute, time.Millisecond)
	a.LastTurn().Observer.OnOpening(session)
}

// keepsTheFirstOfTwo is a press whose first attempt is kept while the second runs, each on a harness thread of its own.
func (a *attemptRig) keepsTheFirstOfTwo(t *testing.T) (press *plays.Attempts, kept string) {
	t.Helper()
	press = a.ask(t, 2)
	a.dispatch(t)
	a.opens(t, 1, "thread-1")
	a.clock = a.clock.Add(time.Minute)
	a.next(t)
	a.opens(t, 2, "thread-2")
	a.exec(t, `INSERT INTO users (id, login, name, avatar_url, created_at, updated_at) VALUES (?, ?, 'Dev', '', 1, 1)`, dev, dev)
	a.exec(t, `INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at, agent_thread_id, agent_seen) VALUES ('conv-ticket-t-1', ?, 'ticket', 't-1', ?, 1, 1, 'thread-2', 'run-9')`, ws, dev)
	kept = a.one(t).Attempts[0].TrailID
	_, err := a.Runner.KeepAttempt(person(t.Context(), dev), press.ID, kept)
	require.NoError(t, err)
	require.Equal(t, []string{"done", "interrupted"}, states(a.one(t)))
	return press, kept
}

// TestKeepAttempt_AGoalsPieceShowsTheAttemptKept: the runs put away are out of the ticket's list, so its goal must not call
// the piece failed, and what it blocks held up, for one of them.
func TestKeepAttempt_AGoalsPieceShowsTheAttemptKept(t *testing.T) {
	a := newAttemptRig(t)
	a.SetGoals(a.store.Goals)
	a.exec(t, `INSERT INTO tickets (id, title, body, status, developer, project_id, position, created_at, updated_at) VALUES ('goal', 'goal', '', 'open', '', ?, 1, 1, 1)`, project)
	a.exec(t, `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('t-1', 'parent', 'goal', 1)`)
	a.ticket("goal")
	_, kept := a.keepsTheFirstOfTwo(t)

	goal, err := a.Runner.GoalRuns(as(t.Context(), dev), "goal")
	require.NoError(t, err)
	assert.Equal(t, []any{plays.GoalPieceDone, kept}, []any{goal.Pieces[0].State, goal.Pieces[0].TrailID})
}

// TestKeepAttempt_TheTicketsThreadGoesOnInIt: the thread's agent session is the last attempt's, whose pull request keeping
// closed, so a follow-up there would change work nobody sees.
func TestKeepAttempt_TheTicketsThreadGoesOnInIt(t *testing.T) {
	a := newAttemptRig(t)
	thread := func() (session, seen, run string) {
		require.NoError(t, a.db.QueryRowContext(t.Context(), `SELECT agent_thread_id, agent_seen FROM conversations`).Scan(&session, &seen))
		tr, err := a.store.PlayTrails.LatestTrailInConversation(t.Context(), "conv-ticket-t-1")
		require.NoError(t, err)
		return session, seen, tr.HarnessSessionID
	}
	press, kept := a.keepsTheFirstOfTwo(t)
	session, seen, run := thread()
	assert.Equal(t, []string{"thread-1", "", "thread-1"}, []string{session, seen, run}, "how far the other thread was read says nothing of this one")

	_, err := a.Runner.UnkeepAttempt(person(t.Context(), dev), press.ID)
	require.NoError(t, err)
	session, _, run = thread()
	assert.Equal(t, []string{"thread-2", "thread-2"}, []string{session, run}, "taken back, it is the newest one's again")

	a.exec(t, `UPDATE conversations SET agent_thread_id = 'thread-chat', agent_seen = 'run-3'`)
	_, err = a.Runner.KeepAttempt(person(t.Context(), dev), press.ID, kept)
	require.NoError(t, err)
	session, seen, _ = thread()
	assert.Equal(t, []string{"thread-chat", "run-3"}, []string{session, seen}, "a session started since stays the thread's")
}

// TestRunAttempts_AStrangersTicketMergedInTakesANewPress: the press was a yes to the ticket as its person read it, so text a
// stranger wrote that came later starts no further attempt; on a ticket a stranger wrote all along each one starts.
func TestRunAttempts_AStrangersTicketMergedInTakesANewPress(t *testing.T) {
	stranger := func(f *plays.Facts) { f.Stranger = true }
	for name, tt := range map[string]struct {
		before []func(*plays.Facts)
		want   []string
	}{
		"merged in after the press": {nil, []string{"done", "skipped"}},
		"there at the press":        {[]func(*plays.Facts){stranger}, []string{"done", "starting"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAttemptRig(t)
			a.ticket("t-1", tt.before...)
			_, err := a.Runner.RunAttempts(person(t.Context(), dev).Context(), a.input(), 2)
			require.NoError(t, err)
			a.dispatch(t)
			a.ticket("t-1", stranger)
			a.next(t)
			assert.Equal(t, tt.want, states(a.one(t)))
		})
	}
}
