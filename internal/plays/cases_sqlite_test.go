package plays_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
)

const startCommit = "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"

// benchAgent is the computers a case runs on: work is what an agent does once its prompt is out, nil for done at once.
type benchAgent struct {
	mu       sync.Mutex
	readyErr error
	work     func(ctx context.Context, t plays.CaseTurn) error
	check    plays.CaseCheck
	checkErr error
	endErr   error
	turns    []plays.CaseTurn
	checked  []string
	ended    []plays.CaseAgentTurn
}

func (b *benchAgent) Ready(_ context.Context, _ plays.CaseTurn, base string) (string, error) {
	if b.readyErr != nil {
		return "", b.readyErr
	}
	if base != "" {
		return base, nil
	}
	return startCommit, nil
}

func (b *benchAgent) Run(ctx context.Context, t plays.CaseTurn, opening func(sessionID, turnID string) error) (string, error) {
	b.mu.Lock()
	b.turns = append(b.turns, t)
	n := len(b.turns)
	b.mu.Unlock()
	if err := opening(fmt.Sprintf("s-%d", n), fmt.Sprintf("turn-%d", n)); err != nil {
		return "", err
	}
	if b.work != nil {
		if err := b.work(ctx, t); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("/work/%d", n), nil
}

func (b *benchAgent) End(_ context.Context, t plays.CaseAgentTurn) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ended = append(b.ended, t)
	return b.endErr
}

func (b *benchAgent) Check(_ context.Context, _ plays.CaseTurn, folder, command string, _ time.Duration) (plays.CaseCheck, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.checked = append(b.checked, folder+": "+command)
	return b.check, b.checkErr
}

// untilStopped is an agent at work until its run is ended.
func untilStopped(ctx context.Context, _ plays.CaseTurn) error {
	<-ctx.Done()
	return context.Cause(ctx)
}

// caseRig is the ticket play Fix it with two versions of its text on real SQLite, and a run of it on t-1 that ended. dev
// may change the play; tester, who started that run, may run it.
type caseRig struct {
	*rig
	agent *benchAgent
	play  *plays.Play
	trail string
}

// newCaseRig is called inside synctest.Test, so waiting for the agents a press starts is synctest.Wait.
func newCaseRig(t *testing.T) *caseRig {
	t.Helper()
	c := &caseRig{rig: newRigOn(&rig{clock: time.Now().UTC()}, openStore(t), time.Now), agent: &benchAgent{}}
	c.Runner.SetCases(c.store.PlayCases, c.agent)
	c.GrantAlso(dev, permissions.PlaysWrite, permissions.TicketsRead)
	c.GrantAlso(tester, permissions.TicketsRead)
	c.play = &plays.Play{ID: ids.New(), WorkspaceID: ws, Label: "Fix it", Type: plays.TypeTicket, Instructions: "First text.", Enabled: true,
		Inputs: []plays.Input{{Name: "area", Type: "text"}}, ExcludedProjectIDs: []string{}, CreatedAt: c.clock, UpdatedAt: c.clock}
	require.NoError(t, c.store.Plays.Create(t.Context(), c.play, plays.Revision{Instructions: &plays.NewVersion{Body: "First text."}}))
	c.play.Instructions = "Second text."
	c.savePlay(t, plays.Revision{Instructions: &plays.NewVersion{Body: "Second text."}})
	c.ticket("t-1")
	c.SetTicketText("t-1", "Login fails", "It says nothing.")
	c.trail = c.ran(t, plays.TargetTicket, "t-1", plays.TrailDone)
	t.Cleanup(synctest.Wait)
	return c
}

func (c *caseRig) savePlay(t *testing.T, rev plays.Revision) {
	t.Helper()
	require.NoError(t, c.store.Plays.Update(t.Context(), c.play, rev))
}

// ran is a run of the play by tester, told more than the play says.
func (c *caseRig) ran(t *testing.T, on plays.TargetType, id string, state plays.TrailState) string {
	t.Helper()
	trail := &plays.Trail{ID: ids.New(), WorkspaceID: ws, PlayID: c.play.ID, PlayLabel: c.play.Label, TargetType: on, TargetID: id, ProjectID: project,
		StarterID: tester, Via: plays.ViaWeb, SelectedMemoryIDs: []string{}, CustomInstructions: "Keep it small.", Inputs: map[string]string{"area": "login", "gone": "old"},
		State: state, StartedAt: c.clock}
	require.NoError(t, c.store.PlayTrails.CreateTrail(t.Context(), trail))
	return trail.ID
}

func (c *caseRig) save(t *testing.T) *plays.Case {
	t.Helper()
	saved, err := c.Runner.SaveCase(person(t.Context(), dev), c.trail, plays.CaseInput{Check: "go test ./login"})
	require.NoError(t, err)
	return saved
}

// press runs the case as who, having read what it holds now.
func (c *caseRig) press(t *testing.T, who, caseID string, versions ...int) ([]plays.CaseRun, error) {
	t.Helper()
	detail, err := c.Runner.GetCase(as(t.Context(), who), caseID)
	require.NoError(t, err)
	return c.Runner.RunCase(person(t.Context(), who), caseID, versions, detail.Shown)
}

func (c *caseRig) pressed(t *testing.T, caseID string, versions ...int) []plays.CaseRun {
	t.Helper()
	runs, err := c.press(t, dev, caseID, versions...)
	require.NoError(t, err)
	require.Len(t, runs, len(versions))
	synctest.Wait()
	return runs
}

func (c *caseRig) run(t *testing.T, id string) *plays.CaseRun {
	t.Helper()
	run, err := c.store.PlayCases.GetRun(t.Context(), id)
	require.NoError(t, err)
	return run
}

func (c *caseRig) onRecord(t *testing.T) int {
	t.Helper()
	turns, err := c.store.PlayCases.Turns(t.Context(), "")
	require.NoError(t, err)
	return len(turns)
}

func TestSaveCase_RefusesWhatCannotBeTriedAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		c.ticket("t-2")
		good := plays.CaseInput{Check: "make test"}
		for name, tc := range map[string]struct {
			who, trail string
			in         plays.CaseInput
			want       error
		}{
			"no command":          {dev, c.trail, plays.CaseInput{Check: " "}, apperrs.ErrInvalid},
			"a long command":      {dev, c.trail, plays.CaseInput{Check: strings.Repeat("a", 2049)}, apperrs.ErrInvalid},
			"a command's secret":  {dev, c.trail, plays.CaseInput{Check: "DB_PASSWORD=" + "hunter2hunter2 make test"}, apperrs.ErrInvalid},
			"a branch as commit":  {dev, c.trail, plays.CaseInput{Check: "make test", BaseCommit: "master"}, apperrs.ErrInvalid},
			"no run":              {dev, "", good, apperrs.ErrInvalid},
			"an unknown run":      {dev, "tr-none", good, apperrs.ErrNotFound},
			"who may only run it": {tester, c.trail, good, apperrs.ErrForbidden},
			"who sees no play":    {"u-out", c.trail, good, apperrs.ErrNotFound},
			"a run still going":   {dev, c.ran(t, plays.TargetTicket, "t-2", plays.TrailRunning), good, apperrs.ErrConflict},
			"a run on a stack":    {dev, c.ran(t, plays.TargetStack, "s-1", plays.TrailDone), good, apperrs.ErrInvalid},
			"a ticket since gone": {dev, c.ran(t, plays.TargetTicket, "t-gone", plays.TrailDone), good, apperrs.ErrNotFound},
		} {
			_, err := c.Runner.SaveCase(person(t.Context(), tc.who), tc.trail, tc.in)
			assert.ErrorIs(t, err, tc.want, name)
		}
		_, total, err := c.Runner.ListCases(as(t.Context(), dev), c.play.ID, false, paging.Window{})
		require.NoError(t, err)
		assert.Zero(t, total)
	})
}

// TestSaveCase_KeepsItsOwnCopyOfTheTicketWithoutItsSecrets: a later edit of the ticket never changes what is tried again.
func TestSaveCase_KeepsItsOwnCopyOfTheTicketWithoutItsSecrets(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		c.ticket("t-1", func(f *plays.Facts) { f.Stranger = true })
		c.SetTicketText("t-1", "Login fails", "DB_PASSWORD="+"hunter2hunter2")
		saved, err := c.Runner.SaveCase(person(t.Context(), dev), " "+c.trail+" ", plays.CaseInput{Check: " make test ", BaseCommit: "0A1B2C3"})
		require.NoError(t, err)
		c.SetTicketText("t-1", "Another ticket now", "Other words.")

		got, err := c.Runner.GetCase(as(t.Context(), tester), saved.ID)
		require.NoError(t, err)
		assert.Equal(t, []any{"Login fails", "t-1", "make test", "0a1b2c3", dev}, []any{got.Title, got.TicketKey, got.Check, got.BaseCommit, got.CreatedBy})
		assert.NotContains(t, got.Handed.Body, "hunter2")
		assert.True(t, got.Handed.Stranger)
		assert.Equal(t, "login-"+tester, got.Handed.ToldBy, "whose words they are, not who saved it")
		assert.Equal(t, map[string]string{"area": "login"}, got.Handed.Inputs, "an input the play no longer has is left out")
		assert.Contains(t, outboxed(t, c.store), plays.TopicCaseChanged)
	})
}

func TestCases_AreSeenOnlyWithThePlayAndTheProjectsTickets(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		first := c.save(t)
		require.NoError(t, c.Runner.ArchiveCase(person(t.Context(), dev), first.ID, true))
		c.save(t)
		other := c.rig.play(t, "Other")

		list := func(who, playID string, archived bool, w paging.Window) (int, int) {
			items, total, err := c.Runner.ListCases(as(t.Context(), who), playID, archived, w)
			require.NoError(t, err)
			return len(items), total
		}
		for name, tc := range map[string]struct {
			who, play   string
			archived    bool
			w           paging.Window
			most, total int
		}{
			"live":           {tester, c.play.ID, false, paging.Window{}, 2, 2},
			"a page of them": {tester, c.play.ID, false, paging.Window{Offset: 1}, 1, 2},
			"archived":       {tester, c.play.ID, true, paging.Window{}, 1, 1},
			"another play's": {tester, other.ID, false, paging.Window{}, 0, 0},
		} {
			items, total := list(tc.who, tc.play, tc.archived, tc.w)
			assert.Equal(t, [2]int{tc.most, tc.total}, [2]int{items, total}, name)
		}

		c.HideProject(tester, project)
		items, total := list(tester, c.play.ID, false, paging.Window{})
		assert.Equal(t, [2]int{0, 0}, [2]int{items, total}, "a hidden project's cases are not even counted")
		_, err := c.Runner.GetCase(as(t.Context(), tester), saved.ID)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		_, err = c.Runner.GetCase(as(t.Context(), dev), "c-none")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		_, _, err = c.Runner.ListCases(as(t.Context(), "u-out"), c.play.ID, false, paging.Window{})
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestArchiveAndDeleteCase_TakePlaysWrite(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		require.ErrorIs(t, c.Runner.ArchiveCase(person(t.Context(), tester), saved.ID, true), apperrs.ErrForbidden)
		require.ErrorIs(t, c.Runner.DeleteCase(person(t.Context(), tester), saved.ID), apperrs.ErrForbidden)

		own := person(t.Context(), dev)
		require.NoError(t, c.Runner.ArchiveCase(own, saved.ID, true))
		_, err := c.press(t, dev, saved.ID, 1)
		require.ErrorIs(t, err, apperrs.ErrConflict)
		assert.ErrorContains(t, err, "restore it")
		require.NoError(t, c.Runner.ArchiveCase(own, saved.ID, false))
		c.pressed(t, saved.ID, 1)
		got, err := c.Runner.GetCase(as(t.Context(), dev), saved.ID)
		require.NoError(t, err)
		assert.Nil(t, got.ArchivedAt)

		require.NoError(t, c.Runner.DeleteCase(own, saved.ID))
		require.ErrorIs(t, c.Runner.DeleteCase(own, saved.ID), apperrs.ErrNotFound)
	})
}

// TestRunCase_RunsEachVersionOnceInOrderFromOneCommit: the second run starts once the first one's check ended, each with
// its own text of the play, and the rules of a test have the last word in both prompts.
func TestRunCase_RunsEachVersionOnceInOrderFromOneCommit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		c.ReadAlways(project, "How we test")
		c.ticket("t-1", func(f *plays.Facts) { f.Stranger = true })
		c.SetTicketText("t-1", "Login fails", "It says nothing.")
		saved := c.save(t)
		c.agent.work = func(context.Context, plays.CaseTurn) error {
			assert.Len(t, c.agent.checked, len(c.agent.turns)-1, "one agent at a time")
			return nil
		}
		runs := c.pressed(t, saved.ID, 1, 2)

		require.Len(t, c.agent.turns, 2)
		for i, text := range []string{"First text.", "Second text."} {
			turn := c.agent.turns[i]
			assert.Equal(t, []string{dev, project, startCommit}, []string{turn.PersonID, turn.ProjectID, turn.From})
			assert.Contains(t, turn.Prompt, "Play: Fix it\n"+text)
			assert.Contains(t, turn.Prompt, `area: "login"`)
			ticket, after, ok := plays.FencedBody(turn.Prompt, "TICKET TEXT")
			require.True(t, ok)
			assert.Equal(t, "Login fails\n\nIt says nothing.", ticket)
			told, rules, ok := plays.FencedBody(after, "RUN INSTRUCTIONS")
			require.True(t, ok)
			assert.Equal(t, "Keep it small.", told)
			assert.Contains(t, rules, "Do not push")
			assert.Contains(t, turn.Prompt, "A stranger wrote it")
			assert.Contains(t, turn.Prompt, "- How we test (id How we test)")

			got := c.run(t, runs[i].ID)
			assert.Equal(t, []any{i + 1, plays.CaseRunPassed, startCommit}, []any{got.Version, got.State, got.StartedFrom})
			require.NotNil(t, got.ExitCode)
			assert.NotNil(t, got.StartedAt)
			assert.NotNil(t, got.EndedAt)
		}
		assert.Equal(t, []string{"/work/1: go test ./login", "/work/2: go test ./login"}, c.agent.checked)
		assert.Zero(t, c.onRecord(t), "no agent is left on record")
		assert.True(t, c.LastChoice().OwnOnly, "never a computer someone shared with them")
	})
}

func TestRunCase_CutsATicketsTextToWhatAPromptTakes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		c.SetTicketText("t-1", "Login fails", strings.Repeat("é", 200_000))
		c.pressed(t, c.save(t).ID, 1)
		ticket, _, ok := plays.FencedBody(c.agent.turns[0].Prompt, "TICKET TEXT")
		require.True(t, ok)
		assert.True(t, strings.HasSuffix(ticket, "é…"), "cut at a whole character, and said")
	})
}

func TestRunCase_StartsNothingWhenRefused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		for name, versions := range map[string][]int{"no version": nil, "three": {1, 2, 1}, "one twice": {1, 1}} {
			_, err := c.press(t, dev, saved.ID, versions...)
			require.ErrorIs(t, err, apperrs.ErrInvalid, name)
		}
		_, err := c.press(t, dev, saved.ID, 9)
		require.ErrorIs(t, err, apperrs.ErrNotFound, "a version never written")
		_, err = c.Runner.RunCase(person(t.Context(), dev), saved.ID, []int{1}, "")
		require.ErrorIs(t, err, apperrs.ErrConflict, "without having read the case")
		detail, err := c.Runner.GetCase(as(t.Context(), dev), saved.ID)
		require.NoError(t, err)
		c.ReadAlways(project, "A new memory")
		_, err = c.Runner.RunCase(person(t.Context(), dev), saved.ID, []int{1}, detail.Shown)
		require.ErrorIs(t, err, apperrs.ErrConflict, "a memory was added since they read it")

		c.Refuse("setup_required")
		_, err = c.press(t, dev, saved.ID, 1)
		require.ErrorIs(t, err, apperrs.ErrInvalid, "no computer takes it")
		c.Refuse("")
		c.agent.readyErr = fmt.Errorf("%w: the folder has no such commit", apperrs.ErrInvalid)
		_, err = c.press(t, dev, saved.ID, 1)
		require.ErrorContains(t, err, "no such commit")
		c.agent.readyErr = nil

		c.Exclude(tester, c.play.ID)
		_, err = c.press(t, tester, saved.ID, 1)
		require.ErrorIs(t, err, apperrs.ErrForbidden, "who may not run the play")
		c.play.ExcludedProjectIDs = []string{project}
		c.savePlay(t, plays.Revision{})
		_, err = c.press(t, dev, saved.ID, 1)
		require.ErrorContains(t, err, "excluded")
		c.play.ExcludedProjectIDs, c.play.Enabled = []string{}, false
		c.savePlay(t, plays.Revision{})
		_, err = c.press(t, dev, saved.ID, 1)
		require.ErrorContains(t, err, "switched off")

		assert.Empty(t, c.agent.turns)
		got, err := c.Runner.GetCase(as(t.Context(), dev), saved.ID)
		require.NoError(t, err)
		assert.Empty(t, got.Runs)
	})
}

// TestRunCase_SaysHowItEnded: only a check that ran to its exit code passes or fails a text; anything else has no verdict.
func TestRunCase_SaysHowItEnded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		failing := func(err error) func(context.Context, plays.CaseTurn) error {
			return func(context.Context, plays.CaseTurn) error { return err }
		}
		for name, tc := range map[string]struct {
			work     func(context.Context, plays.CaseTurn) error
			check    plays.CaseCheck
			checkErr error
			want     plays.CaseRunState
			says     string
			output   string
		}{
			"a passing check":  {nil, plays.CaseCheck{Output: "ok"}, nil, plays.CaseRunPassed, "", "ok"},
			"a failing check":  {nil, plays.CaseCheck{ExitCode: 2, Output: "DB_PASSWORD=" + "hunter2hunter2"}, nil, plays.CaseRunFailed, "", "DB_PASSWORD=[masked secret]"},
			"a check cut off":  {nil, plays.CaseCheck{Reason: "it took over 15 minutes", Output: "half"}, nil, plays.CaseRunError, "it took over 15 minutes", "half"},
			"no check started": {nil, plays.CaseCheck{}, errors.New("no shell"), plays.CaseRunError, "no shell", ""},
			"an agent's error": {failing(errors.New("the model refused")), plays.CaseCheck{}, nil, plays.CaseRunError, "the model refused", ""},
			"an endless agent": {untilStopped, plays.CaseCheck{}, nil, plays.CaseRunError, "did not finish within 1h0m0s", ""},
		} {
			c.agent.work, c.agent.check, c.agent.checkErr = tc.work, tc.check, tc.checkErr
			runs := c.pressed(t, saved.ID, 1)
			time.Sleep(61 * time.Minute)
			synctest.Wait()
			got := c.run(t, runs[0].ID)
			assert.Equal(t, tc.want, got.State, name)
			assert.Contains(t, got.Error, tc.says, name)
			assert.Equal(t, tc.output, got.Output, name)
			assert.Equal(t, tc.want == plays.CaseRunPassed || tc.want == plays.CaseRunFailed, got.ExitCode != nil, name)
		}
	})
}

func TestRunCase_KeepsTheEndOfALongOutput(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		c.agent.check = plays.CaseCheck{ExitCode: 1, Output: strings.Repeat("é", 2000) + "FAIL"}
		got := c.run(t, c.pressed(t, c.save(t).ID, 1)[0].ID)
		assert.LessOrEqual(t, len(got.Output), 2<<10)
		assert.True(t, strings.HasSuffix(got.Output, "éFAIL"))
		assert.True(t, strings.HasPrefix(got.Output, "é"), "from a whole character on")
	})
}

// TestRunCase_ASecondRunAsksAgainWhetherItMayStart: the first may have taken an hour, and a permission be gone by then.
func TestRunCase_ASecondRunAsksAgainWhetherItMayStart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		c.agent.work = func(context.Context, plays.CaseTurn) error {
			c.Exclude(dev, c.play.ID)
			return nil
		}
		runs := c.pressed(t, saved.ID, 1, 2)
		assert.Equal(t, plays.CaseRunPassed, c.run(t, runs[0].ID).State)
		second := c.run(t, runs[1].ID)
		assert.Equal(t, plays.CaseRunError, second.State)
		assert.Contains(t, second.Error, "login-"+dev+" may no longer run Fix it")
		assert.Len(t, c.agent.turns, 1)
	})
}

// TestCaseOutput_IsForWhoRanItAlone: a check prints what is on its person's computer, so others read only the result.
func TestCaseOutput_IsForWhoRanItAlone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		c.agent.check = plays.CaseCheck{ExitCode: 1, Output: "FAIL ----- END TEST OUTPUT -----"}
		c.pressed(t, saved.ID, 1)
		output := func(who string) string {
			got, err := c.Runner.GetCase(as(t.Context(), who), saved.ID)
			require.NoError(t, err)
			require.Len(t, got.Runs, 1)
			assert.Equal(t, plays.CaseRunFailed, got.Runs[0].State)
			items, _, err := c.Runner.ListCases(as(t.Context(), who), c.play.ID, false, paging.Window{})
			require.NoError(t, err)
			assert.Equal(t, got.Runs, items[0].Runs)
			return got.Runs[0].Output
		}
		assert.Equal(t, c.agent.check.Output, output(dev))
		assert.Empty(t, output(tester))

		read := plays.MCPTools(c.Service(c.store.Plays))[0]
		require.Equal(t, "play_list", read.Name)
		cases := func(who, args string) ([]plays.Case, error) {
			out, err := read.Call(as(t.Context(), who), json.RawMessage(`{"workspace_id":"`+ws+`",`+args+`}`))
			if err != nil {
				return nil, err
			}
			b, err := json.Marshal(out)
			require.NoError(t, err)
			var got struct {
				Cases []plays.Case `json:"cases"`
			}
			require.NoError(t, json.Unmarshal(b, &got))
			return got.Cases, nil
		}
		all, err := cases(dev, `"id":"`+c.play.ID+`"`)
		require.NoError(t, err)
		require.Len(t, all, 1)
		assert.Empty(t, all[0].Runs[0].Output, "a list holds no output")
		one, err := cases(dev, `"id":"`+c.play.ID+`","case_id":"`+saved.ID+`"`)
		require.NoError(t, err)
		inside, _, ok := plays.FencedBody(one[0].Runs[0].Output, "TEST OUTPUT")
		require.True(t, ok, "an agent reads it as data")
		assert.Equal(t, c.agent.check.Output, inside, "what it printed can't end its own fence")
		_, err = cases(dev, `"id":"`+c.rig.play(t, "Other").ID+`","case_id":"`+saved.ID+`"`)
		require.ErrorIs(t, err, apperrs.ErrNotFound, "another play's case")
		_, err = cases(dev, `"id":"`+c.play.ID+`","case_id":"c-none"`)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}

// TestStopCaseRun_StopsThatRunAloneAndOnce: the other text's run goes on, and a run that ended can't be stopped.
func TestStopCaseRun_StopsThatRunAloneAndOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		let := make(chan struct{})
		c.agent.work = func(ctx context.Context, turn plays.CaseTurn) error {
			if strings.Contains(turn.Prompt, "Second text.") {
				return nil
			}
			<-ctx.Done()
			<-let
			return context.Cause(ctx)
		}
		runs := c.pressed(t, saved.ID, 1, 2)
		_, err := c.press(t, dev, saved.ID, 2)
		require.ErrorIs(t, err, apperrs.ErrConflict, "a case runs once at a time")

		require.ErrorIs(t, c.Runner.StopCaseRun(person(t.Context(), tester), runs[0].ID), apperrs.ErrForbidden)
		require.ErrorIs(t, c.Runner.StopCaseRun(person(t.Context(), dev), "r-none"), apperrs.ErrNotFound)
		require.NoError(t, c.Runner.StopCaseRun(person(t.Context(), dev), runs[0].ID))
		assert.Equal(t, plays.CaseRunStopping, c.run(t, runs[0].ID).State, "its agent may still be at work")
		require.ErrorIs(t, c.Runner.StopCaseRun(person(t.Context(), dev), runs[0].ID), apperrs.ErrConflict)
		close(let)
		synctest.Wait()

		assert.Equal(t, plays.CaseRunStopped, c.run(t, runs[0].ID).State)
		assert.Equal(t, plays.CaseRunPassed, c.run(t, runs[1].ID).State)
		require.ErrorIs(t, c.Runner.StopCaseRun(person(t.Context(), dev), runs[1].ID), apperrs.ErrConflict, "it ended")
	})
}

func TestStopCaseRun_ByWhoStartedItNeedsNoWrite(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		c.agent.work = untilStopped
		runs, err := c.press(t, tester, saved.ID, 1)
		require.NoError(t, err)
		synctest.Wait()
		require.NoError(t, c.Runner.StopCaseRun(person(t.Context(), tester), runs[0].ID))
		synctest.Wait()
		assert.Equal(t, plays.CaseRunStopped, c.run(t, runs[0].ID).State)
	})
}

// TestCaseRun_WhoseAgentCantBeReached_HoldsTheCaseUntilItIsKnownToBeOver: another agent in its place would be two at work,
// so nothing else starts, and the computer coming back ends it.
func TestCaseRun_WhoseAgentCantBeReached_HoldsTheCaseUntilItIsKnownToBeOver(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		saved := c.save(t)
		c.agent.work = func(context.Context, plays.CaseTurn) error { return plays.ErrCaseAgentGoing }
		runs := c.pressed(t, saved.ID, 1, 2)
		left := c.run(t, runs[0].ID)
		assert.Equal(t, plays.CaseRunStopping, left.State)
		assert.Contains(t, left.Error, "can't be reached")
		second := c.run(t, runs[1].ID)
		assert.Equal(t, plays.CaseRunError, second.State)
		assert.Contains(t, second.Error, "not started")
		_, err := c.press(t, dev, saved.ID, 1)
		require.ErrorIs(t, err, apperrs.ErrConflict)

		c.Runner.ComputerBack(t.Context(), "c-other")
		synctest.Wait()
		assert.Empty(t, c.agent.ended, "another computer's news says nothing of it")
		c.agent.endErr = errors.New("away again")
		c.Runner.ComputerBack(t.Context(), "c-"+dev)
		synctest.Wait()
		assert.Equal(t, plays.CaseRunStopping, c.run(t, runs[0].ID).State)
		assert.Equal(t, 1, c.onRecord(t))
		c.agent.endErr = nil
		c.Runner.ComputerBack(t.Context(), "c-"+dev)
		synctest.Wait()
		require.Len(t, c.agent.ended, 2)
		assert.Equal(t, []string{"s-1", "turn-1", dev}, []string{c.agent.ended[1].SessionID, c.agent.ended[1].TurnID, c.agent.ended[1].PersonID})
		assert.Equal(t, plays.CaseRunStopped, c.run(t, runs[0].ID).State)
		assert.Zero(t, c.onRecord(t))
		c.Runner.ComputerBack(t.Context(), "c-"+dev)
		synctest.Wait()
		assert.Len(t, c.agent.ended, 2, "nothing is left to end")

		c.agent.work = nil
		c.pressed(t, saved.ID, 1)
	})
}

// TestCaseRuns_EndWithWhatTheyRanFor: an agent nobody can see or stop any more is stopped, and only that one's.
func TestCaseRuns_EndWithWhatTheyRanFor(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		c.agent.work = untilStopped
		saved := c.save(t)
		event := func(handle func(context.Context, eventbus.Event) error, field string) func(string) {
			return func(id string) {
				require.NoError(t, handle(t.Context(), eventbus.Event{Payload: []byte(`{"` + field + `":"` + id + `"}`)}))
			}
		}
		for name, tc := range map[string]struct {
			end  func(id string)
			id   string
			says string
		}{
			"the account":   {func(id string) { c.Runner.EndCaseRunsOf(t.Context(), id) }, dev, "account"},
			"the play":      {func(id string) { c.Runner.EndCaseRunsOfPlay(t.Context(), id) }, c.play.ID, "deleted"},
			"the project":   {event(c.Runner.HandleProjectDeleted, "project_id"), project, "deleted"},
			"the workspace": {event(c.Runner.HandleWorkspaceArchived, "workspace_id"), ws, "archived"},
		} {
			runs := c.pressed(t, saved.ID, 1)
			for _, other := range []string{"", "someone-elses"} {
				tc.end(other)
				synctest.Wait()
				require.Equal(t, plays.CaseRunRunning, c.run(t, runs[0].ID).State, name)
			}
			tc.end(tc.id)
			got := c.run(t, runs[0].ID)
			assert.Equal(t, plays.CaseRunError, got.State, "%s: ended before it returns", name)
			assert.Contains(t, got.Error, tc.says, name)
			synctest.Wait()
		}
		for _, handle := range []func(context.Context, eventbus.Event) error{c.Runner.HandleProjectDeleted, c.Runner.HandleWorkspaceArchived, c.Runner.HandleComputerRemoved} {
			require.ErrorIs(t, handle(t.Context(), eventbus.Event{Payload: []byte(`{`)}), apperrs.ErrFatal, "retrying it can't help")
		}
	})
}

func TestDeleteCase_EndsItsAgentButWaitsOnlySoLong(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		let := make(chan struct{})
		c.agent.work = func(ctx context.Context, _ plays.CaseTurn) error {
			<-ctx.Done()
			<-let
			return context.Cause(ctx)
		}
		saved := c.save(t)
		c.pressed(t, saved.ID, 1, 2)
		before := time.Now()
		require.NoError(t, c.Runner.DeleteCase(person(t.Context(), dev), saved.ID))
		assert.Less(t, time.Since(before), time.Minute)
		_, err := c.Runner.GetCase(as(t.Context(), dev), saved.ID)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		assert.Equal(t, 1, c.onRecord(t), "the agent stays on record until it is over")
		close(let)
		synctest.Wait()
		assert.Zero(t, c.onRecord(t))
		assert.Len(t, c.agent.turns, 1, "the other run never starts")
	})
}

// TestEndCaseRunsAfterRestart_EndsWhatNobodyFollows: a run with no agent on record ends with the reason, one with an agent
// once that is stopped, and an agent whose case was deleted meanwhile is stopped all the same.
func TestEndCaseRunsAfterRestart_EndsWhatNobodyFollows(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		cases := c.store.PlayCases
		left := func(run string, state plays.CaseRunState, agent bool) *plays.Case {
			saved := c.save(t)
			r := plays.CaseRun{ID: run, CaseID: saved.ID, Version: 1, PersonID: dev, State: state, CreatedAt: c.clock}
			require.NoError(t, cases.AddRuns(t.Context(), saved.ID, []plays.CaseRun{r}))
			if agent {
				require.NoError(t, cases.OpenTurn(t.Context(), plays.CaseAgentTurn{RunID: run, CaseID: saved.ID, PersonID: dev, ComputerID: "c-" + dev, SessionID: "s", TurnID: "turn", OpenedAt: c.clock}))
			}
			return saved
		}
		left("r-queued", plays.CaseRunQueued, false)
		left("r-running", plays.CaseRunRunning, true)
		require.NoError(t, cases.DeleteCase(t.Context(), left("r-deleted", plays.CaseRunRunning, true).ID))

		c.agent.endErr = errors.New("away")
		require.NoError(t, c.Runner.EndCaseRunsAfterRestart(t.Context()))
		synctest.Wait()
		queued := c.run(t, "r-queued")
		assert.Equal(t, plays.CaseRunError, queued.State)
		assert.Contains(t, queued.Error, "Nexul restarted")
		assert.Equal(t, plays.CaseRunStopping, c.run(t, "r-running").State)
		assert.Equal(t, 2, c.onRecord(t))

		c.agent.endErr = nil
		require.NoError(t, c.Runner.HandleComputerRemoved(t.Context(), eventbus.Event{Payload: []byte(`{"computer_id":""}`)}))
		synctest.Wait()
		assert.Equal(t, 2, c.onRecord(t), "no computer named, none asked")
		require.NoError(t, c.Runner.HandleComputerRemoved(t.Context(), eventbus.Event{Payload: []byte(`{"computer_id":"c-` + dev + `"}`)}))
		synctest.Wait()
		assert.Equal(t, plays.CaseRunStopped, c.run(t, "r-running").State)
		assert.Zero(t, c.onRecord(t))
	})
}

// TestCaseRun_CutByTheServersStop_SaysNothing: the next boot says the true reason, which this process can't know.
func TestCaseRun_CutByTheServersStop_SaysNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		stop, let := make(chan struct{}), make(chan error)
		c.StopServer(stop)
		saved := c.save(t)
		c.agent.work = func(context.Context, plays.CaseTurn) error { return <-let }
		runs := c.pressed(t, saved.ID, 1)
		close(stop)
		let <- errors.New("connection closed")
		synctest.Wait()
		assert.Equal(t, plays.CaseRunRunning, c.run(t, runs[0].ID).State)
		require.NoError(t, c.Runner.EndCaseRunsAfterRestart(t.Context()))
		assert.Contains(t, c.run(t, runs[0].ID).Error, "Nexul restarted")
	})
}

func TestCases_OnAServerWithout_AreNotFound(t *testing.T) {
	t.Parallel()
	r := newRig(t, openStore(t))
	r.GrantAlso(dev, permissions.PlaysWrite, permissions.TicketsRead)
	play := r.play(t, "Fix it")
	own := person(t.Context(), dev)
	_, _, err := r.Runner.ListCases(own.Context(), play.ID, false, paging.Window{})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = r.Runner.GetCase(own.Context(), "c-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, r.Runner.StopCaseRun(own, "r-1"), apperrs.ErrNotFound)
	require.NoError(t, r.Runner.EndCaseRunsAfterRestart(t.Context()))
	require.NoError(t, r.Runner.HandleComputerRemoved(t.Context(), eventbus.Event{Payload: []byte(`{"computer_id":"c-1"}`)}))
}

// call sends a request as who: on their own device, or with a token of theirs.
func call(t *testing.T, h http.Handler, who string, device bool, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(identity.WithActor(t.Context(), identity.Actor{ID: who, Session: device}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCaseHandler_AnswersAPersonAndRefusesATokensWrites(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := newCaseRig(t)
		h := plays.NewRunHandler(c.Runner, nil).Routes()
		saveAt := "/api/plays/runs/" + c.trail + "/case"
		c.agent.work = untilStopped
		rec := call(t, h, dev, true, http.MethodPost, saveAt, `{"check":"make test"}`)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		var saved plays.Case
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))
		at := "/api/plays/cases/" + saved.ID

		for _, w := range []struct{ method, path, body string }{
			{http.MethodPost, saveAt, `{"check":"make test"}`}, {http.MethodPatch, at, `{"archived":true}`}, {http.MethodDelete, at, ""},
			{http.MethodPost, at + "/runs", `{"versions":[1]}`}, {http.MethodPost, "/api/plays/case-runs/r-1/stop", ""},
		} {
			assert.Equal(t, http.StatusForbidden, call(t, h, dev, false, w.method, w.path, w.body).Code, "%s %s with a token", w.method, w.path)
			if w.body != "" {
				assert.Equal(t, http.StatusBadRequest, call(t, h, dev, true, w.method, w.path, `{`).Code, "%s %s broken", w.method, w.path)
			}
		}

		rec = call(t, h, dev, false, http.MethodGet, at, "")
		require.Equal(t, http.StatusOK, rec.Code, "a token reads")
		var detail plays.CaseDetail
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
		rec = call(t, h, dev, true, http.MethodPost, at+"/runs", `{"versions":[1],"shown":"`+detail.Shown+`"}`)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		var runs []plays.CaseRun
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runs))
		require.Len(t, runs, 1)
		synctest.Wait()
		assert.Equal(t, http.StatusNoContent, call(t, h, dev, true, http.MethodPost, "/api/plays/case-runs/"+runs[0].ID+"/stop", "").Code)
		synctest.Wait()

		assert.Equal(t, http.StatusNoContent, call(t, h, dev, true, http.MethodPatch, at, `{"archived":true}`).Code)
		total := func(query string) int {
			rec := call(t, h, dev, true, http.MethodGet, "/api/plays/cases?play_id="+c.play.ID+query, "")
			require.Equal(t, http.StatusOK, rec.Code)
			var page struct {
				Items []plays.Case `json:"items"`
				Total int          `json:"total"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
			return page.Total
		}
		assert.Equal(t, []int{0, 1}, []int{total(""), total("&archived=true")})
		assert.Equal(t, http.StatusNoContent, call(t, h, dev, true, http.MethodDelete, at, "").Code)
		assert.Equal(t, http.StatusNotFound, call(t, h, dev, true, http.MethodGet, at, "").Code)
	})
}
