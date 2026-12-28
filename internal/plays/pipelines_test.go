package plays_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
)

// gateRoles is the workspace's roles by id: a name, then its holders.
type gateRoles map[string][]string

func (g gateRoles) RoleNames(ctx context.Context, workspaceID string, roleIDs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range roleIDs {
		if name, _, err := g.RoleOf(ctx, workspaceID, id); err == nil && name != "" {
			out[id] = name
		}
	}
	return out, nil
}

func (g gateRoles) RoleOf(_ context.Context, _, roleID string) (string, []string, error) {
	r := g[roleID]
	if len(r) == 0 {
		return "", nil, nil
	}
	return r[0], r[1:], nil
}

// pipelineRig is the pipeline "Ship it" on real SQLite: Plan, the gate Plan check, Build, the gate Sign-off that r-lead
// decides. dev may change the ticket t-1; tester holds r-lead.
type pipelineRig struct {
	*rig
	db          *sql.DB
	plan, build *plays.Play
	roles       gateRoles
	pipeline    *plays.Pipeline
}

func newPipelineRig(t *testing.T) *pipelineRig {
	t.Helper()
	db := migrated.DB(t)
	p := &pipelineRig{rig: newRig(t, storage.New(db, []byte("0123456789abcdef0123456789abcdef"))), db: db, roles: gateRoles{"r-lead": {"Lead", tester}}}
	p.SetPipelines(p.store.Pipelines, p.roles)
	p.runsAtOnce(10)
	p.GrantAlso(dev, permissions.PlaysWrite, permissions.PlaysDelete, permissions.TicketsWrite)
	p.plan, p.build = p.play(t, "Plan"), p.play(t, "Build")
	for _, u := range []string{dev, tester} {
		p.exec(t, `INSERT INTO users (id, login, name, avatar_url, created_at, updated_at) VALUES (?, ?, ?, '', 1, 1)`, u, u, u)
	}
	_, err := db.ExecContext(t.Context(), `INSERT INTO tickets (id, title, body, status, project_id, created_at, updated_at) VALUES ('t-1', 'Login', '', 'open', ?, 1, 1)`, project)
	require.NoError(t, err)
	p.ticket("t-1")
	p.pipeline, err = p.Runner.SavePipeline(as(t.Context(), dev), "", plays.PipelineInput{WorkspaceID: ws, Name: "Ship it", Steps: []plays.PipelineStep{
		{Kind: plays.PipelinePlay, PlayID: p.plan.ID}, {Kind: plays.PipelineGate, Name: "Plan check"},
		{Kind: plays.PipelinePlay, PlayID: p.build.ID}, {Kind: plays.PipelineGate, Name: "Sign-off", RoleID: "r-lead"},
	}})
	require.NoError(t, err)
	return p
}

func (p *pipelineRig) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := p.db.ExecContext(t.Context(), q, args...)
	require.NoError(t, err)
}

func (p *pipelineRig) start(t *testing.T) *plays.PipelineRun {
	t.Helper()
	run, err := p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", p.pipeline.Rev)
	require.NoError(t, err)
	p.dispatch(t)
	return run
}

func (p *pipelineRig) now(t *testing.T) *plays.PipelineRun {
	t.Helper()
	run, err := p.Runner.PipelineOn(as(t.Context(), dev), "t-1")
	require.NoError(t, err)
	return run
}

// finish ends the run going on the ticket as state and passes again, a minute later.
func (p *pipelineRig) finish(t *testing.T, state plays.TrailState, lastError string) {
	t.Helper()
	going := p.activeOn(t, "t-1")
	require.Len(t, going, 1)
	ended := p.clock
	going[0].State, going[0].EndedAt, going[0].LastError = state, &ended, lastError
	require.NoError(t, p.store.PlayTrails.UpdateTrail(t.Context(), going[0]))
	p.clock = p.clock.Add(time.Minute)
	p.dispatch(t)
}

func (p *pipelineRig) decide(t *testing.T, by string, d plays.PipelineDecision) (*plays.PipelineRun, error) {
	t.Helper()
	run := p.now(t)
	if d.Rev == 0 {
		d.Rev = run.Rev
	}
	out, err := p.Runner.DecideGate(person(t.Context(), by), run.ID, d)
	p.dispatch(t)
	return out, err
}

func (p *pipelineRig) going(t *testing.T) string {
	t.Helper()
	trails := p.activeOn(t, "t-1")
	if len(trails) == 0 {
		return ""
	}
	return trails[0].PlayLabel + " as " + trails[0].StarterID
}

// TestPipeline_RunsItsPlaysInOrderAsWhoStartedItAndStopsAtEachGate walks one all the way: a gate holds the next play back
// until its person approves, each play runs once, and only on its starter's own computers.
func TestPipeline_RunsItsPlaysInOrderAsWhoStartedItAndStopsAtEachGate(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	assert.Equal(t, "Plan as "+dev, p.going(t))
	assert.True(t, p.LastChoice().OwnOnly, "never a computer someone shared with them")

	_, err := p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", p.pipeline.Rev)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a ticket has one open pipeline")

	p.finish(t, plays.TrailDone, "")
	assert.Empty(t, p.going(t), "the gate holds Build back")
	run := p.now(t)
	assert.Equal(t, plays.PipelineWaiting, run.State)
	assert.True(t, run.CanDecide)
	assert.Contains(t, outboxed(t, p.store), plays.TopicPipelineGateWaiting)

	_, err = p.decide(t, dev, plays.PipelineDecision{Approve: true})
	require.NoError(t, err)
	assert.Equal(t, "Build as "+dev, p.going(t))
	p.finish(t, plays.TrailDone, "")
	assert.False(t, p.now(t).CanDecide, "changing the ticket is not holding the gate's role")
	_, err = p.decide(t, dev, plays.PipelineDecision{Approve: true})
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	_, err = p.decide(t, tester, plays.PipelineDecision{Approve: true, Note: "Good."})
	require.NoError(t, err)
	run = p.now(t)
	assert.Equal(t, plays.PipelineDone, run.State)
	var steps []plays.PipelineOutcome
	for _, e := range run.Log {
		steps = append(steps, e.Outcome)
	}
	assert.Equal(t, []plays.PipelineOutcome{plays.OutcomeDone, plays.OutcomeApproved, plays.OutcomeDone, plays.OutcomeApproved}, steps)
	assert.Len(t, p.queued(t, "t-1"), 2, "each play ran once")
}

// TestPipeline_WorkSentBackBySomeoneElseWaitsForWhosePaysForIt: another person's send back starts nothing on the starter's
// computer; the starter's own goes at once. Either way the play is handed the note, fenced.
func TestPipeline_WorkSentBackBySomeoneElseWaitsForWhosePaysForIt(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	p.finish(t, plays.TrailDone, "")
	_, err := p.decide(t, dev, plays.PipelineDecision{Approve: true})
	require.NoError(t, err)
	p.finish(t, plays.TrailDone, "")

	for name, d := range map[string]plays.PipelineDecision{
		"without a note":       {To: 2},
		"to a gate":            {To: 1, Note: "Again."},
		"to the gate itself":   {To: 3, Note: "Again."},
		"to before the start":  {To: -1, Note: "Again."},
		"with too long a note": {To: 2, Note: strings.Repeat("a", 4001)},
	} {
		_, err := p.decide(t, tester, d)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}

	run, err := p.decide(t, tester, plays.PipelineDecision{To: 2, Note: "Handle ```empty``` names."})
	require.NoError(t, err)
	assert.Equal(t, plays.PipelineStopped, run.State)
	assert.Empty(t, p.going(t), "nobody else spends the starter's computer")
	_, err = p.Runner.ResumePipeline(person(t.Context(), tester), run.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	_, err = p.Runner.ResumePipeline(person(t.Context(), dev), run.ID)
	require.NoError(t, err)
	p.dispatch(t)
	assert.Equal(t, "Build as "+dev, p.going(t))
	woke := p.queued(t, "t-1")[0].Wake
	assert.Contains(t, woke, "at the gate \"Sign-off\"")
	assert.NotContains(t, woke, "```empty```", "the note can't close its own fence")

	p.finish(t, plays.TrailDone, "")
	p.roles["r-lead"] = []string{"Lead", dev}
	_, err = p.decide(t, dev, plays.PipelineDecision{To: 0, Note: "Plan it again."})
	require.NoError(t, err)
	assert.Equal(t, "Plan as "+dev, p.going(t), "one's own send back is one's own yes")
}

// TestPipeline_StopsWhenAPlayDoesNotFinishAndSaysWhy covers each way a play's run ends short; the step runs again only when
// its person says so.
func TestPipeline_StopsWhenAPlayDoesNotFinishAndSaysWhy(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(t *testing.T, p *pipelineRig)
		want string
	}{
		"failed":      {func(t *testing.T, p *pipelineRig) { p.finish(t, plays.TrailFailed, "the harness went silent") }, "the harness went silent"},
		"interrupted": {func(t *testing.T, p *pipelineRig) { p.finish(t, plays.TrailInterrupted, "") }, "its run was stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPipelineRig(t)
			p.start(t)
			tc.end(t, p)
			run := p.now(t)
			assert.Equal(t, plays.PipelineStopped, run.State)
			assert.Equal(t, tc.want, run.Reason)
			p.dispatch(t)
			assert.Empty(t, p.going(t), "it is not tried again by itself")
			_, err := p.Runner.ResumePipeline(person(t.Context(), dev), run.ID)
			require.NoError(t, err)
			p.dispatch(t)
			assert.Equal(t, "Plan as "+dev, p.going(t))
		})
	}

	t.Run("its queued run is cancelled", func(t *testing.T) {
		p := newPipelineRig(t)
		p.Offline(true)
		p.start(t)
		_, err := p.Runner.CancelQueued(as(t.Context(), dev), p.only(t, "t-1").ID)
		require.NoError(t, err)
		p.dispatch(t)
		assert.Equal(t, plays.PipelineStopped, p.now(t).State)
	})
}

func TestPipeline_CancelledDropsItsQueuedRunAndStartsNothing(t *testing.T) {
	p := newPipelineRig(t)
	p.Offline(true)
	run := p.start(t)
	_, err := p.Runner.CancelPipeline(person(t.Context(), tester), run.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "neither its starter nor someone who may change the ticket")
	_, err = p.Runner.CancelPipeline(person(t.Context(), dev), run.ID)
	require.NoError(t, err)
	p.Offline(false)
	p.clock = p.clock.Add(2 * time.Minute)
	p.dispatch(t)
	assert.Empty(t, p.going(t))
	assert.Equal(t, plays.PipelineCancelled, p.now(t).State)
	p.start(t)
	assert.Equal(t, "Plan as "+dev, p.going(t), "a cancelled one leaves the ticket free for another")
}

// TestPipeline_WaitsForTheTicketToBeFree: a run someone pressed keeps the step off the ticket, not out of the pipeline.
func TestPipeline_WaitsForTheTicketToBeFree(t *testing.T) {
	p := newPipelineRig(t)
	p.press(t, p.build.ID, "t-1", tester)
	p.start(t)
	assert.Equal(t, plays.PipelineRunning, p.now(t).State)
	assert.Empty(t, p.queued(t, "t-1"))
	assert.Equal(t, time.Minute, p.dispatch(t), "looked at again, since what frees the ticket may not wake the queue")
	p.endRuns(t, "t-1")
	p.dispatch(t)
	assert.Equal(t, "Plan as "+dev, p.going(t))
}

// TestPipeline_ADecisionIsForTheGateItsPersonRead: two people at one gate decide it once, and an old page never decides
// the next gate.
func TestPipeline_ADecisionIsForTheGateItsPersonRead(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	p.finish(t, plays.TrailDone, "")
	read := p.now(t).Rev
	_, err := p.decide(t, dev, plays.PipelineDecision{Approve: true, Rev: read})
	require.NoError(t, err)
	p.finish(t, plays.TrailDone, "")
	_, err = p.decide(t, tester, plays.PipelineDecision{Approve: true, Rev: read})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Equal(t, plays.PipelineWaiting, p.now(t).State)
}

// TestPipeline_AChangeLeavesTheOnesGoingAsTheyStarted: taking the gate out, or deleting the pipeline, never opens the gate
// of one already on a ticket.
func TestPipeline_AChangeLeavesTheOnesGoingAsTheyStarted(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	_, err := p.Runner.SavePipeline(as(t.Context(), dev), p.pipeline.ID, plays.PipelineInput{Name: "Ship it", Steps: []plays.PipelineStep{{Kind: plays.PipelinePlay, PlayID: p.build.ID}}})
	require.NoError(t, err)
	require.NoError(t, p.Runner.DeletePipeline(as(t.Context(), dev), p.pipeline.ID))
	p.finish(t, plays.TrailDone, "")
	run := p.now(t)
	assert.Equal(t, plays.PipelineWaiting, run.State)
	assert.Len(t, run.Steps, 4)
}

// TestPipeline_AGateWhoseRoleIsGoneOpensToNobody: it is not handed to whoever may change the ticket instead.
func TestPipeline_AGateWhoseRoleIsGoneOpensToNobody(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	p.finish(t, plays.TrailDone, "")
	_, err := p.decide(t, dev, plays.PipelineDecision{Approve: true})
	require.NoError(t, err)
	delete(p.roles, "r-lead")
	p.finish(t, plays.TrailDone, "")
	for _, who := range []string{dev, tester} {
		_, err = p.decide(t, who, plays.PipelineDecision{Approve: true})
		require.ErrorIs(t, err, apperrs.ErrConflict, who)
	}
	assert.Equal(t, []string{dev}, p.toldOfGate(t), "whoever started it, or it waits unseen")
}

func TestPipeline_AGateIsToldToItsRolesHoldersElseToWhoStartedIt(t *testing.T) {
	for name, tc := range map[string]struct{ holders, told []string }{
		"held":           {[]string{tester}, []string{tester}},
		"held by nobody": {nil, []string{dev}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPipelineRig(t)
			p.roles["r-lead"] = append([]string{"Lead"}, tc.holders...)
			p.start(t)
			p.finish(t, plays.TrailDone, "")
			_, err := p.decide(t, dev, plays.PipelineDecision{Approve: true})
			require.NoError(t, err)
			p.finish(t, plays.TrailDone, "")
			assert.Equal(t, tc.told, p.toldOfGate(t))
		})
	}
}

// toldOfGate is who the last gate reached was told to.
func (p *pipelineRig) toldOfGate(t *testing.T) []string {
	t.Helper()
	rows, err := p.store.Outbox.Unpublished(t.Context(), 1000)
	require.NoError(t, err)
	var told plays.PipelineWaitEvent
	for _, r := range rows {
		if r.Topic == plays.TopicPipelineGateWaiting {
			require.NoError(t, json.Unmarshal(r.Payload, &told))
		}
	}
	return told.UserIDs
}

func TestStartPipeline_TakesTheRightToRunEveryPlayInIt(t *testing.T) {
	p := newPipelineRig(t)
	p.Exclude(dev, p.build.ID)
	_, err := p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", p.pipeline.Rev)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "not found out only once the first play has spent its tokens")
	assert.Nil(t, p.now(t))
}

// TestStartPipeline_RefusesAGateNobodyCanDecide: its role was deleted since the pipeline was saved, so the plays before it
// would spend their tokens to reach a gate that never opens.
func TestStartPipeline_RefusesAGateNobodyCanDecide(t *testing.T) {
	p := newPipelineRig(t)
	delete(p.roles, "r-lead")
	_, err := p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", p.pipeline.Rev)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, "the workspace has no role r-lead, which decides step 4; change the pipeline first")
	assert.Nil(t, p.now(t))
}

func TestPipelineOn_NamesNoPlayTheReaderCannotSee(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	p.finish(t, plays.TrailFailed, "secret plan failed")
	p.Hide(tester, p.plan.ID)
	run, err := p.Runner.PipelineOn(as(t.Context(), tester), "t-1")
	require.NoError(t, err)
	assert.Empty(t, run.Steps[0].Name)
	assert.Empty(t, run.Reason)
	assert.Empty(t, run.Log[0].TrailID+run.Log[0].Note)
	assert.Equal(t, "Build", run.Steps[2].Name)
}

func TestSavePipeline_Refuses(t *testing.T) {
	p := newPipelineRig(t)
	doc := p.docPlay(t, "Check a doc")
	step := plays.PipelineStep{Kind: plays.PipelinePlay, PlayID: p.plan.ID}
	p.Hide(dev, p.build.ID)
	elsewhere := p.play(t, "Elsewhere").ID
	p.exec(t, `INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-other', 'Other', 'other', 1, 1)`)
	p.exec(t, `UPDATE plays SET workspace_id = 'ws-other' WHERE id = ?`, elsewhere)
	for name, tc := range map[string]struct {
		who  string
		in   plays.PipelineInput
		want error
	}{
		"someone who can't write plays": {tester, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{step}}, apperrs.ErrForbidden},
		"no name":                       {dev, plays.PipelineInput{Name: " ", Steps: []plays.PipelineStep{step}}, apperrs.ErrInvalid},
		"a name in use":                 {dev, plays.PipelineInput{Name: "ship IT", Steps: []plays.PipelineStep{step}}, apperrs.ErrConflict},
		"no steps":                      {dev, plays.PipelineInput{Name: "A"}, apperrs.ErrInvalid},
		"too many steps":                {dev, plays.PipelineInput{Name: "A", Steps: slices.Repeat([]plays.PipelineStep{step}, 21)}, apperrs.ErrInvalid},
		"gates alone":                   {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{{Kind: plays.PipelineGate, Name: "Look"}}}, apperrs.ErrInvalid},
		"a gate with no name":           {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{step, {Kind: plays.PipelineGate}}}, apperrs.ErrInvalid},
		"a role the workspace hasn't":   {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{step, {Kind: plays.PipelineGate, Name: "Look", RoleID: "r-else"}}}, apperrs.ErrInvalid},
		"a doc play":                    {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{{Kind: plays.PipelinePlay, PlayID: doc}}}, apperrs.ErrInvalid},
		"an unknown play":               {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{{Kind: plays.PipelinePlay, PlayID: "nope"}}}, apperrs.ErrInvalid},
		"a play hidden from them":       {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{{Kind: plays.PipelinePlay, PlayID: p.build.ID}}}, apperrs.ErrInvalid},
		"another workspace's play":      {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{{Kind: plays.PipelinePlay, PlayID: elsewhere}}}, apperrs.ErrInvalid},
		"an unknown kind":               {dev, plays.PipelineInput{Name: "A", Steps: []plays.PipelineStep{step, {Kind: "script"}}}, apperrs.ErrInvalid},
	} {
		tc.in.WorkspaceID = ws
		_, err := p.Runner.SavePipeline(as(t.Context(), tc.who), "", tc.in)
		require.ErrorIs(t, err, tc.want, name)
	}
}

func outboxed(t *testing.T, store *storage.Store) []string {
	t.Helper()
	rows, err := store.Outbox.Unpublished(t.Context(), 1000)
	require.NoError(t, err)
	topics := make([]string, 0, len(rows))
	for _, r := range rows {
		topics = append(topics, r.Topic)
	}
	return topics
}

// TestPipeline_ARunThatNeverStartsStopsItInTheSamePass covers every way the front of the queue ends a step's run without
// starting it. Nothing wakes the queue for such an end, so the pass that decided it has to stop the pipeline, and it then
// sleeps with nothing left to do.
func TestPipeline_ARunThatNeverStartsStopsItInTheSamePass(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(t *testing.T, p *pipelineRig)
		want string
	}{
		"its play was disabled": {func(t *testing.T, p *pipelineRig) {
			p.exec(t, `UPDATE plays SET enabled = 0 WHERE id = ?`, p.plan.ID)
		}, `play "Plan" is disabled`},
		"its play was deleted": {func(t *testing.T, p *pipelineRig) { p.exec(t, `DELETE FROM plays WHERE id = ?`, p.plan.ID) }, "the play was removed"},
		"its play no longer runs in the project": {func(t *testing.T, p *pipelineRig) {
			p.exec(t, `UPDATE plays SET excluded_project_ids = ? WHERE id = ?`, `["`+project+`"]`, p.plan.ID)
		}, "is excluded from this project"},
		"its play is hidden from the starter": {func(_ *testing.T, p *pipelineRig) { p.Hide(dev, p.plan.ID) }, "can no longer open this ticket"},
		"the ticket was merged away":          {func(_ *testing.T, p *pipelineRig) { p.ticket("t-1", func(f *plays.Facts) { f.Merged = true }) }, "the ticket was merged into another"},
		"the start failed":                    {func(_ *testing.T, p *pipelineRig) { p.FailStarts(errors.New("the tunnel broke")) }, "the tunnel broke"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPipelineRig(t)
			run, err := p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", p.pipeline.Rev)
			require.NoError(t, err)
			tc.end(t, p)

			wait := p.dispatch(t)

			got, err := p.store.Pipelines.GetPipelineRun(t.Context(), run.ID)
			require.NoError(t, err)
			assert.Equal(t, plays.PipelineStopped, got.State)
			assert.Contains(t, got.Reason, tc.want)
			assert.NotContains(t, got.Reason, "invalid:")
			assert.Equal(t, time.Duration(-1), wait)
		})
	}
}

// TestPipeline_AClosedAccountEndsIt: a gate approved after its starter's account closed runs nothing as them.
func TestPipeline_AClosedAccountEndsIt(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	p.finish(t, plays.TrailDone, "")
	p.exec(t, `UPDATE users SET account_status = 'disabled' WHERE id = ?`, dev)
	_, err := p.decide(t, dev, plays.PipelineDecision{Approve: true})
	require.NoError(t, err)
	assert.Empty(t, p.going(t))
	run := p.now(t)
	assert.Equal(t, plays.PipelineCancelled, run.State)
	assert.Contains(t, run.Reason, "account")
}

// TestPipeline_ADoneTicketStartsNoFurtherStep: as a goal's done piece starts none; reopened, its person starts it again.
func TestPipeline_ADoneTicketStartsNoFurtherStep(t *testing.T) {
	p := newPipelineRig(t)
	p.start(t)
	p.finish(t, plays.TrailDone, "")
	p.exec(t, `UPDATE tickets SET finished_at = 5 WHERE id = 't-1'`)
	_, err := p.decide(t, dev, plays.PipelineDecision{Approve: true})
	require.NoError(t, err)
	assert.Empty(t, p.going(t))
	run := p.now(t)
	assert.Equal(t, plays.PipelineStopped, run.State)
	assert.Equal(t, "the ticket is done", run.Reason)

	p.exec(t, `UPDATE tickets SET finished_at = NULL WHERE id = 't-1'`)
	_, err = p.Runner.ResumePipeline(person(t.Context(), dev), run.ID)
	require.NoError(t, err)
	p.dispatch(t)
	assert.Equal(t, "Build as "+dev, p.going(t))
}

// TestPipeline_AStrangersTicketMergedInTakesANewYes: the start was a yes to the ticket as its person read it, so a
// stranger's text that came after waits for them to read it, also on a ticket that was a stranger's already.
func TestPipeline_AStrangersTicketMergedInTakesANewYes(t *testing.T) {
	for name, was := range map[string]bool{"our own ticket": false, "a stranger's ticket": true} {
		t.Run(name, func(t *testing.T) {
			p := newPipelineRig(t)
			p.ticket("t-1", func(f *plays.Facts) { f.Stranger = was })
			p.start(t)
			require.Equal(t, "Plan as "+dev, p.going(t), "the press on the ticket is a yes to it as it stands")
			p.finish(t, plays.TrailDone, "")
			p.ticket("t-1", func(f *plays.Facts) { f.Stranger = true })
			p.exec(t, `INSERT INTO tickets (id, title, body, status, project_id, position, created_at, updated_at) VALUES ('t-mail', 'Mail', '', 'open', ?, 1, 1, 1)`, project)
			p.exec(t, `INSERT INTO ticket_merges (ticket_id, into_id, state, merged_by, merged_at, created_at) VALUES ('t-mail', 't-1', 'merged', ?, ?, ?)`, dev, p.clock.Unix(), p.clock.Unix())
			p.clock = p.clock.Add(time.Minute)

			_, err := p.decide(t, dev, plays.PipelineDecision{Approve: true})
			require.NoError(t, err)
			assert.Empty(t, p.going(t))
			run := p.now(t)
			assert.Equal(t, plays.PipelineStopped, run.State)
			assert.Contains(t, run.Reason, "stranger")

			_, err = p.Runner.ResumePipeline(person(t.Context(), dev), run.ID)
			require.NoError(t, err)
			p.dispatch(t)
			assert.Equal(t, "Build as "+dev, p.going(t))
		})
	}
}

// TestStartPipeline_IsAYesToTheListItsPersonRead: a gate taken out, or a play added, after they opened it is not agreed to.
func TestStartPipeline_IsAYesToTheListItsPersonRead(t *testing.T) {
	p := newPipelineRig(t)
	saved, err := p.Runner.SavePipeline(as(t.Context(), dev), p.pipeline.ID, plays.PipelineInput{Name: "Ship it", Steps: []plays.PipelineStep{{Kind: plays.PipelinePlay, PlayID: p.build.ID}}})
	require.NoError(t, err)
	_, err = p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", p.pipeline.Rev)
	require.ErrorIs(t, err, plays.ErrPipelineChanged)
	assert.Nil(t, p.now(t))
	_, err = p.Runner.StartPipeline(person(t.Context(), dev), p.pipeline.ID, "t-1", saved.Rev)
	require.NoError(t, err)
}

// TestPipeline_SaysWhoMayNotRunItsPlayInASentence: its people read the reason, so it names who lost what and never the
// permission's id or the error's class.
func TestPipeline_SaysWhoMayNotRunItsPlayInASentence(t *testing.T) {
	for name, tt := range map[string]struct {
		lose func(p *pipelineRig)
		want string
	}{
		"the right to run the play": {func(p *pipelineRig) { p.Exclude(dev, p.plan.ID) }, "login-u-dev may no longer run Plan here; someone who manages the play or their roles can let them again"},
		"sight of the play":         {func(p *pipelineRig) { p.Hide(dev, p.plan.ID) }, "login-u-dev can no longer open this ticket or the play Plan"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPipelineRig(t)
			p.Offline(true)
			p.start(t)
			tt.lose(p)
			p.Offline(false)
			p.clock = p.clock.Add(2 * time.Minute)
			p.dispatch(t)
			run := p.now(t)
			assert.Equal(t, []any{plays.PipelineStopped, tt.want}, []any{run.State, run.Reason})
		})
	}
}

// TestPipeline_APlayRunByHandWhileItsStepWaitedStopsItSayingSo: the hand run was nobody's yes to go on, so its person reads
// who ran it and goes on by pressing Run it again.
func TestPipeline_APlayRunByHandWhileItsStepWaitedStopsItSayingSo(t *testing.T) {
	p := newPipelineRig(t)
	p.Offline(true)
	p.start(t)
	p.clock = p.clock.Add(time.Minute)
	p.press(t, p.plan.ID, "t-1", tester)
	p.Offline(false)
	p.endRuns(t, "t-1")
	p.clock = p.clock.Add(2 * time.Minute)
	p.dispatch(t)
	run := p.now(t)
	assert.Equal(t, []any{plays.PipelineStopped, "already ran: login-u-tester started Plan here while this run waited"}, []any{run.State, run.Reason})

	_, err := p.Runner.ResumePipeline(person(t.Context(), dev), run.ID)
	require.NoError(t, err)
	p.dispatch(t)
	assert.Equal(t, "Plan as "+dev, p.going(t))
}
