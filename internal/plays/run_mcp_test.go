package plays

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

func TestRunMCPTools_ErrorPaths(t *testing.T) {
	tests := []struct {
		name  string
		actor string
		tool  string
		args  string
		want  error
	}{
		{"play_run without a target id is invalid", starter, "play_run", `{"play_id":"play-fix","target_type":"ticket"}`, apperrs.ErrInvalid},
		{"a ticket play on a doc is invalid", starter, "play_run", `{"play_id":"play-fix","target_type":"doc","target_id":"d-1"}`, apperrs.ErrInvalid},
		{"play_run of a missing play", starter, "play_run", `{"play_id":"missing","target_type":"ticket","target_id":"t-1"}`, apperrs.ErrNotFound},
		{"play_run of a play the caller can't see", "stranger", "play_run", `{"play_id":"play-fix","target_type":"ticket","target_id":"t-1"}`, apperrs.ErrNotFound},
		{"queue and attempts do not go together", starter, "play_run", `{"play_id":"play-fix","target_type":"ticket","target_id":"t-1","queue":true,"attempts":2}`, apperrs.ErrInvalid},
		{"trail_list needs an id or a target", starter, "trail_list", `{"target_type":"ticket"}`, apperrs.ErrInvalid},
		{"trail_list of a missing trail", starter, "trail_list", `{"id":"missing"}`, apperrs.ErrNotFound},
		{"a stranger cannot read a trail", "stranger", "trail_list", `{"id":"tr-1"}`, apperrs.ErrNotFound},
		{"trail_update needs stop or continue", starter, "trail_update", `{"id":"tr-1"}`, apperrs.ErrInvalid},
		{"trail_update takes no answer: only a person on their own device answers", starter, "trail_update", `{"id":"tr-1","answer":{"q1":{"text":"x"}}}`, apperrs.ErrInvalid},
		{"stopping a missing trail", starter, "trail_update", `{"id":"missing","stop":true}`, apperrs.ErrNotFound},
		{"a stranger cannot stop someone's run", "stranger", "trail_update", `{"id":"tr-1","stop":true}`, apperrs.ErrNotFound},
		{"stopping a finished run conflicts", starter, "trail_update", `{"id":"tr-1","stop":true}`, apperrs.ErrConflict},
		{"play_run without a play or the decisions check is invalid", starter, "play_run", `{"target_type":"ticket","target_id":"t-1"}`, apperrs.ErrInvalid},
		{"the decisions check without a ticket id is invalid", starter, "play_run", `{"decisions_check":true,"target_type":"ticket"}`, apperrs.ErrInvalid},
		{"the decisions check runs on tickets only", starter, "play_run", `{"decisions_check":true,"target_type":"doc","target_id":"d-1"}`, apperrs.ErrInvalid},
		{"the decisions check takes no play", starter, "play_run", `{"decisions_check":true,"play_id":"play-fix","target_type":"ticket","target_id":"t-1"}`, apperrs.ErrInvalid},
		{"the decisions check takes no run choices", starter, "play_run", `{"decisions_check":true,"target_type":"ticket","target_id":"t-1","model":"x"}`, apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture()
			seededTrail(f, "tr-1", TargetTicket, ticketID, fixedNow)
			_, err := callTool(t, RunMCPTools(f.runner), ctxAs(tt.actor), tt.tool, tt.args)
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func TestTrailList_MissingTrailNamesTheListCall(t *testing.T) {
	f := newRunnerFixture()
	_, err := callTool(t, RunMCPTools(f.runner), ctxAs(starter), "trail_list", `{"id":"missing"}`)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Contains(t, err.Error(), "trail_list with target_type and target_id")
}

func TestPlayRun_RefusalsNameTheRecoveryTools(t *testing.T) {
	f := newRunnerFixture()
	tools := RunMCPTools(f.runner)
	ctx := ctxAs(starter)

	_, err := callTool(t, tools, ctx, "play_run", `{"play_id":"missing","target_type":"ticket","target_id":"t-1"}`)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Contains(t, err.Error(), "play_list shows the plays")

	run := `{"play_id":"play-fix","target_type":"ticket","target_id":"t-1"}`
	_, err = callTool(t, tools, ctx, "play_run", run)
	require.NoError(t, err)
	<-f.turns.done
	_, err = callTool(t, tools, ctx, "play_run", run)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "trail_update with stop ends it")

	f = newRunnerFixture()
	f.harness.unlinked = true
	_, err = callTool(t, RunMCPTools(f.runner), ctx, "play_run", run)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "call play_run again with computer_id and t3_project_id; computer_list lists their computers")
}

func TestPlayRun_ThenTrailList(t *testing.T) {
	f := newRunnerFixture()
	tools := RunMCPTools(f.runner)
	ctx := ctxAs(starter)

	out, err := callTool(t, tools, ctx, "play_run", `{"play_id":"play-fix","target_type":"ticket","target_id":"t-1",`+
		`"memory_ids":["m-pick"],"custom_instructions":"go"}`)
	require.NoError(t, err)
	<-f.turns.done
	run := out.(trailSummary)
	assert.Equal(t, ViaMCP, run.Via, "MCP runs carry their provenance")
	assert.Equal(t, TrailStarting, run.State)
	assert.Equal(t, "conv-ticket-"+ticketID, run.ConversationID)

	t.Run("a target's trails, newest first", func(t *testing.T) {
		out, err := callTool(t, tools, ctx, "trail_list", `{"target_type":"ticket","target_id":"t-1"}`)
		require.NoError(t, err)
		page := out.(mcptool.Page[trailSummary])
		require.Len(t, page.Items, 1)
		assert.Equal(t, run.ID, page.Items[0].ID)
	})
	t.Run("play_id filters them", func(t *testing.T) {
		out, err := callTool(t, tools, ctx, "trail_list", `{"target_type":"ticket","target_id":"t-1","play_id":"play-doc"}`)
		require.NoError(t, err)
		assert.Empty(t, out.(mcptool.Page[trailSummary]).Items)
	})
	t.Run("an id returns the trail with its run choices", func(t *testing.T) {
		out, err := callTool(t, tools, ctx, "trail_list", `{"id":"`+run.ID+`"}`)
		require.NoError(t, err)
		got := out.(trailDetail)
		assert.Equal(t, run.ID, got.ID)
		assert.Equal(t, []string{alwaysMem, pickedMem}, got.SelectedMemoryIDs)
		assert.Equal(t, "go", got.CustomInstructions)
	})
}

func TestPlayRun_HarnessChoicePassesThrough(t *testing.T) {
	f := newRunnerFixture()
	f.harness.resolved = HarnessChoice{ComputerID: "c-resolved", Provider: "claude", Model: "sonnet-5"}

	out, err := callTool(t, RunMCPTools(f.runner), ctxAs(starter), "play_run", `{"play_id":"play-fix","target_type":"ticket",`+
		`"target_id":"t-1","computer_id":"c-picked","t3_project_id":"t3-nexul","provider":"claude","model":"sonnet-5"}`)
	require.NoError(t, err)
	<-f.turns.done

	assert.Equal(t, HarnessChoice{ComputerID: "c-picked", HarnessProjectID: "t3-nexul", Provider: "claude", Model: "sonnet-5", EveryTool: true}, f.harness.lastChoice,
		"the T3 project reaches pairing, which saves it with the computer as the caller's link")
	got, err := f.runner.GetTrail(ctxAs(starter), out.(trailSummary).ID)
	require.NoError(t, err)
	assert.Equal(t, "c-resolved", got.ComputerID)
}

func TestTrailList_ReturnsTheNewestStepsWithoutRawDetail(t *testing.T) {
	f := newRunnerFixture()
	tr := seededTrail(f, "tr-long", TargetTicket, ticketID, fixedNow)
	for i := range 60 {
		tr.AppendActivity(ActivityEntry{Kind: harness.ActivityToolCall, Tool: "Bash", Summary: fmt.Sprintf("step %d", i),
			Detail: strings.Repeat("x", 100), At: fixedNow.Add(time.Duration(i) * time.Second)})
	}
	require.NoError(t, f.trails.UpdateTrail(t.Context(), tr))
	<-f.trails.terminal
	tools := RunMCPTools(f.runner)

	out, err := callTool(t, tools, ctxAs(starter), "trail_list", `{"id":"tr-long"}`)
	require.NoError(t, err)
	got := out.(trailDetail)
	assert.Equal(t, 60, got.StepsTotal)
	require.Len(t, got.Steps, defaultTrailSteps)
	assert.Equal(t, "step 10", got.Steps[0].Summary)
	assert.Equal(t, "step 59", got.Steps[len(got.Steps)-1].Summary)

	out, err = callTool(t, tools, ctxAs(starter), "trail_list", `{"id":"tr-long","steps":2}`)
	require.NoError(t, err)
	assert.Equal(t, []trailStep{
		{Kind: harness.ActivityToolCall, Tool: "Bash", Summary: "step 58", At: fixedNow.Add(58 * time.Second)},
		{Kind: harness.ActivityToolCall, Tool: "Bash", Summary: "step 59", At: fixedNow.Add(59 * time.Second)},
	}, out.(trailDetail).Steps)
}

func TestTrailUpdate_Stop(t *testing.T) {
	f := newRunnerFixture()
	tools := RunMCPTools(f.runner)
	out, err := callTool(t, tools, ctxAs(starter), "play_run", `{"play_id":"play-fix","target_type":"ticket","target_id":"t-1"}`)
	require.NoError(t, err)
	<-f.turns.done
	releaseUnheldTurn(f, out.(trailSummary).ID)

	stopped, err := callTool(t, tools, ctxAs(starter), "trail_update", `{"id":"`+out.(trailSummary).ID+`","stop":true}`)
	require.NoError(t, err)
	assert.Equal(t, TrailInterrupted, stopped.(trailSummary).State)
}

func TestTrailList_ShowsTheQuestionAWaitingRunAsks(t *testing.T) {
	f := heldFixture(t)
	tools := RunMCPTools(f.runner)
	out, err := callTool(t, tools, ctxAs(starter), "play_run", `{"play_id":"play-fix","target_type":"ticket","target_id":"t-1"}`)
	require.NoError(t, err)
	<-f.turns.done
	id := out.(trailSummary).ID
	obs := f.turns.last().Observer
	obs.OnStarted("sess-1")
	obs.OnQuestion(harness.Question{RequestID: "req-1", Questions: []harness.QuestionItem{{ID: "q1", Text: "Which?", MultiSelect: true}, {ID: "q2", Text: "Name?"}}})

	waiting, err := callTool(t, tools, ctxAs(starter), "trail_list", `{"id":"`+id+`"}`)
	require.NoError(t, err)
	require.NotNil(t, waiting.(trailDetail).Question, "the open question and its ids are readable before answering")
	assert.Equal(t, "q1", waiting.(trailDetail).Question.Questions[0].ID)
}

func TestTrailUpdate_Continue(t *testing.T) {
	f := newRunnerFixture()
	tools := RunMCPTools(f.runner)
	trail := endedRun(t, f)

	_, err := callTool(t, tools, ctxAs(starter), "trail_update", `{"id":"`+trail.ID+`","continue":"more","stop":true}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "one of stop or continue")

	outs := make(chan any, 1)
	go func() {
		out, err := callTool(t, tools, ctxAs(starter), "trail_update", `{"id":"`+trail.ID+`","continue":"Carry on."}`)
		assert.NoError(t, err)
		outs <- out
	}()
	<-f.turns.done
	req := f.turns.last()
	assert.Equal(t, "Carry on.", req.RequestBody)
	req.Observer.OnStarted("th-1")
	assert.Equal(t, TrailRunning, (<-outs).(trailSummary).State)
	assert.Equal(t, ViaWeb, f.trails.all()[0].Via, "the trail keeps who started it; continue starts nothing new")
}

// TestTrailList_PagesWhatTheCallerReadsOnATarget: a target's runs page with an honest total, the caller's own runs and
// those of plays they see, in projects they may open; someone else's computers stay theirs, and a refused thread
// refuses the list only once there is a run to show.
func TestTrailList_PagesWhatTheCallerReadsOnATarget(t *testing.T) {
	f := newRunnerFixture()
	f.perm.hide(starter, "play-hidden")
	f.perm.denyResource(starter, resourceTypeProject, otherProj)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for i, tr := range []Trail{
		{ID: "tr-mine", PlayID: "play-hidden", StarterID: starter, ProjectID: projectID},
		{ID: "tr-seen", PlayID: fixPlayID, StarterID: "u-2", ProjectID: projectID, PassedOver: []PassedOver{{ComputerID: "c-2"}}},
		{ID: "tr-hidden", PlayID: "play-hidden", StarterID: "u-2", ProjectID: projectID},
		{ID: "tr-closed", PlayID: fixPlayID, StarterID: "u-2", ProjectID: otherProj},
	} {
		tr.WorkspaceID, tr.TargetType, tr.TargetID, tr.StartedAt = "ws-1", TargetDoc, docID, at.Add(time.Duration(i)*time.Minute)
		f.trails.byID[tr.ID] = &tr
	}
	tools := RunMCPTools(f.runner)

	out, err := callTool(t, tools, ctxAs(starter), "trail_list", `{"target_type":"doc","target_id":"d-1","limit":1}`)
	require.NoError(t, err)
	page := out.(mcptool.Page[trailSummary])
	require.Len(t, page.Items, 1)
	assert.Equal(t, "tr-seen", page.Items[0].ID, "newest first")
	assert.Equal(t, 2, page.Total)
	assert.Equal(t, 1, page.NextOffset)
	list, _, err := f.runner.PageTrails(ctxAs(starter), TargetDoc, docID, "", paging.Window{Limit: 1})
	require.NoError(t, err)
	assert.Empty(t, list[0].PassedOver, "another person's computers")

	out, err = callTool(t, tools, ctxAs(starter), "trail_list", `{"target_type":"doc","target_id":"d-1","play_id":"play-hidden"}`)
	require.NoError(t, err)
	assert.Equal(t, 1, out.(mcptool.Page[trailSummary]).Total, "their own run of a play they can't see")

	f.perm.denyResource(starter, resourceTypeDoc, docID)
	_, err = callTool(t, tools, ctxAs(starter), "trail_list", `{"target_type":"doc","target_id":"d-1"}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	out, err = callTool(t, tools, ctxAs(starter), "trail_list", `{"target_type":"doc","target_id":"d-empty"}`)
	require.NoError(t, err)
	assert.Zero(t, out.(mcptool.Page[trailSummary]).Total)
}
