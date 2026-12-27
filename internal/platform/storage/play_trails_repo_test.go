package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/workspace"
)

func newTestTrail(id string, startedAt time.Time) *plays.Trail {
	return &plays.Trail{
		ID: id, WorkspaceID: "ws-1", PlayID: "play-1", PlayLabel: "Fix with AI", TargetType: plays.TargetTicket,
		TargetID: "t-1", ProjectID: "proj-1", ConversationID: "conv-1", StarterID: "u-1", Via: plays.ViaWeb,
		SelectedMemoryIDs: []string{"m-2", "m-1"}, CustomInstructions: "careful",
		State: plays.TrailStarting, StartedAt: startedAt, Activity: []plays.ActivityEntry{},
	}
}

func newTrailStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(context.Background(), newTestWorkspace("ws-1", "Acme")))
	return s
}

func TestPlayTrailsRepo_Create_Get_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	startedAt := time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC)
	tr := newTestTrail("tr-1", startedAt)
	tr.ModelOptions = []harness.OptionSetting{{ID: "effort", Value: "high"}, {ID: "fastMode", Value: false}}
	tr.Inputs = map[string]string{"branch": "main", "dry": "true"}
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), tr))

	got, err := s.PlayTrails.GetTrail(context.Background(), "tr-1")
	require.NoError(t, err)
	assert.Equal(t, "Fix with AI", got.PlayLabel)
	assert.Equal(t, tr.ModelOptions, got.ModelOptions, "the run's model options read back for the next run's choices")
	assert.Equal(t, plays.TargetTicket, got.TargetType)
	assert.Equal(t, plays.ViaWeb, got.Via)
	assert.Equal(t, []string{"m-2", "m-1"}, got.SelectedMemoryIDs, "the repo keeps the order it was handed")
	assert.Equal(t, "careful", got.CustomInstructions)
	assert.Equal(t, tr.Inputs, got.Inputs, "the run's input values read back for starting it again")
	assert.Equal(t, plays.TrailStarting, got.State)
	assert.Equal(t, startedAt, got.StartedAt)
	assert.Nil(t, got.EndedAt)
	assert.Equal(t, []plays.ActivityEntry{}, got.Activity)
	assert.Empty(t, got.HarnessSessionID)
}

func TestPlayTrailsRepo_Update_UsageRoundTripsAndIsAbsentUntilKept(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	tr := newTestTrail("tr-1", at)
	require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	require.NoError(t, s.PlayTrails.UpdateTrail(t.Context(), tr))
	got, err := s.PlayTrails.GetTrail(t.Context(), "tr-1")
	require.NoError(t, err)
	assert.Nil(t, got.Usage)
	assert.Empty(t, got.Turns)

	cached, end := int64(0), at.Add(time.Minute)
	tr.Usage = &harness.TokenUsage{InputTokens: 100, OutputTokens: 10, CachedInputTokens: &cached}
	tr.Turns = []plays.TurnUsage{{StartedAt: at, EndedAt: &end, Usage: tr.Usage, After: "pt#1", Through: "pt#2"}}
	require.NoError(t, s.PlayTrails.UpdateTrail(t.Context(), tr))
	got, err = s.PlayTrails.GetTrail(t.Context(), "tr-1")
	require.NoError(t, err)
	assert.Equal(t, tr.Usage, got.Usage, "a known zero stays a zero")
	assert.Equal(t, tr.Turns, got.Turns)
}

func TestPlayTrailsRepo_Create_FailureReasonRoundTrips(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	tr := newTestTrail("tr-1", time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC))
	tr.State, tr.FailureReason, tr.Provider = plays.TrailFailed, "setup_required", "codex"
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), tr))

	got, err := s.PlayTrails.GetTrail(context.Background(), "tr-1")
	require.NoError(t, err)
	assert.Equal(t, "setup_required", got.FailureReason)
	assert.Equal(t, "codex", got.Provider)
}

func TestPlayTrailsRepo_Create_NoMemories_ReadsBackEmpty(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	tr := newTestTrail("tr-1", time.Now())
	tr.SelectedMemoryIDs = nil
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), tr))

	got, err := s.PlayTrails.GetTrail(context.Background(), "tr-1")
	require.NoError(t, err)
	assert.Equal(t, []string{}, got.SelectedMemoryIDs)
}

func TestPlayTrailsRepo_Create_Duplicate_Conflicts(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), newTestTrail("tr-1", time.Now())))
	err := s.PlayTrails.CreateTrail(context.Background(), newTestTrail("tr-1", time.Now()))
	require.ErrorIs(t, err, apperrs.ErrConflict)
}

func TestPlayTrailsRepo_Get_NotFound(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	_, err := s.PlayTrails.GetTrail(context.Background(), "missing")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestPlayTrailsRepo_Update_PersistsTheRunsMovingParts(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	tr := newTestTrail("tr-1", time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC))
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), tr))

	ended := time.Date(2026, 9, 17, 9, 5, 0, 0, time.UTC)
	tr.State = plays.TrailDone
	tr.HarnessSessionID = "sess-1"
	tr.EndedAt = &ended
	tr.LastError = ""
	tr.ReplyMessageID = "msg-9"
	tr.Activity = []plays.ActivityEntry{{Kind: harness.ActivityToolResult, CallID: "c-1", Tool: "Read", Summary: "Read main.go", Detail: `{"input":{"file_path":"main.go"}}`, At: ended}, {Kind: harness.ActivityText, Summary: "env: " + redact.Masked + " " + redact.Placeholder, At: ended}}
	evt := eventbus.OutboxEvent{ID: "evt-1", Topic: plays.TopicRunFinished, Payload: map[string]any{"outcome": "done"}}
	require.NoError(t, s.PlayTrails.UpdateTrail(context.Background(), tr, evt))

	pending, err := s.Outbox.Unpublished(context.Background(), 10)
	require.NoError(t, err)
	require.Len(t, pending, 1, "the run event rides in the trail update's transaction")
	assert.Equal(t, plays.TopicRunFinished, pending[0].Topic)

	got, err := s.PlayTrails.GetTrail(context.Background(), "tr-1")
	require.NoError(t, err)
	assert.Equal(t, plays.TrailDone, got.State)
	assert.Equal(t, "sess-1", got.HarnessSessionID)
	require.NotNil(t, got.EndedAt)
	assert.Equal(t, ended, *got.EndedAt)
	assert.Equal(t, "msg-9", got.ReplyMessageID)
	assert.Equal(t, tr.Activity, got.Activity, "steps round-trip whole, times in UTC")
	assert.Equal(t, 2, got.Masked, "the secrets the saved steps hide are counted on read")
	assert.Equal(t, "careful", got.CustomInstructions, "the press-time fields are untouched")
}

func TestPlayTrailsRepo_Update_QuestionRoundTripsAndClears(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	tr := newTestTrail("tr-1", time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC))
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), tr))
	got, err := s.PlayTrails.GetTrail(context.Background(), "tr-1")
	require.NoError(t, err)
	assert.Nil(t, got.Question, "a run that never asked stores NULL")

	asked := time.Date(2026, 9, 17, 9, 3, 0, 0, time.UTC)
	tr.State = plays.TrailWaiting
	tr.Question = &plays.TrailQuestion{
		Question: harness.Question{RequestID: "req-1", Questions: []harness.QuestionItem{{ID: "q1", Text: "Proceed?", Header: "Nexul", Options: []harness.QuestionOption{{Label: "Yes", Description: "go on"}, {Label: "No"}}}}},
		AskedAt:  asked,
	}
	require.NoError(t, s.PlayTrails.UpdateTrail(context.Background(), tr))
	got, err = s.PlayTrails.GetTrail(context.Background(), "tr-1")
	require.NoError(t, err)
	assert.Equal(t, plays.TrailWaiting, got.State)
	assert.Equal(t, tr.Question, got.Question)

	active, err := s.PlayTrails.ListActiveTrailsByTargets(context.Background(), plays.TargetTicket, []string{"t-1"})
	require.NoError(t, err)
	assert.Len(t, active, 1, "a waiting run still occupies its target")

	tr.Question.Answer = &harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q1": {Selected: []string{"Yes"}}}}
	tr.State = plays.TrailRunning
	require.NoError(t, s.PlayTrails.UpdateTrail(context.Background(), tr))
	got, err = s.PlayTrails.GetTrail(context.Background(), "tr-1")
	require.NoError(t, err)
	require.NotNil(t, got.Question.Answer)
	assert.Equal(t, []string{"Yes"}, got.Question.Answer.Answers["q1"].Selected)
}

func TestPlayTrailsRepo_Get_LegacyLineActivity_ReadsAsOtherSteps(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), newTestTrail("tr-old", time.Now())))
	_, err := s.db.ExecContext(context.Background(), `UPDATE play_trails SET activity = ? WHERE id = ?`, `["Read main.go","Bash go test"]`, "tr-old")
	require.NoError(t, err)

	got, err := s.PlayTrails.GetTrail(context.Background(), "tr-old")
	require.NoError(t, err)
	assert.Equal(t, []plays.ActivityEntry{
		{Kind: harness.ActivityOther, Summary: "Read main.go"},
		{Kind: harness.ActivityOther, Summary: "Bash go test"},
	}, got.Activity)
}

func TestPlayTrailsRepo_Update_Missing_NotFound(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	err := s.PlayTrails.UpdateTrail(context.Background(), newTestTrail("ghost", time.Now()))
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestPlayTrailsRepo_Claim_MovesOnlyFromTheStateItWasRead(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	ctx := context.Background()
	tr := newTestTrail("tr-1", time.Now())
	tr.State = plays.TrailWaiting
	require.NoError(t, s.PlayTrails.CreateTrail(ctx, tr))

	claimed, err := s.PlayTrails.ClaimTrail(ctx, "tr-1", plays.TrailWaiting, plays.TrailInterrupted)
	require.NoError(t, err)
	assert.True(t, claimed)
	claimed, err = s.PlayTrails.ClaimTrail(ctx, "tr-1", plays.TrailWaiting, plays.TrailRunning)
	require.NoError(t, err)
	assert.False(t, claimed, "a run that already left waiting is not claimed again")

	got, err := s.PlayTrails.GetTrail(ctx, "tr-1")
	require.NoError(t, err)
	assert.Equal(t, plays.TrailInterrupted, got.State)
	assert.NotNil(t, got.EndedAt, "an ended run ends at its claim")
}

// A process that dies right after the claim leaves the row as it is, and a boot reads a last error there as a Stop.
func TestPlayTrailsRepo_Claim_DropsTheLastErrorOnlyOfARunSetGoing(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	for _, tt := range []struct {
		from, to plays.TrailState
		want     string
	}{
		{plays.TrailFailed, plays.TrailRunning, ""},
		{plays.TrailWaiting, plays.TrailInterrupted, "laptop is offline"},
	} {
		tr := newTestTrail("tr-"+string(tt.from), time.Now())
		tr.State, tr.LastError = tt.from, "laptop is offline"
		require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
		claimed, err := s.PlayTrails.ClaimTrail(t.Context(), tr.ID, tt.from, tt.to)
		require.NoError(t, err)
		require.True(t, claimed)
		got, err := s.PlayTrails.GetTrail(t.Context(), tr.ID)
		require.NoError(t, err)
		assert.Equal(t, tt.want, got.LastError, "%s to %s", tt.from, tt.to)
	}
}

func TestPlayTrailsRepo_ListByTarget_NewestFirst(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	base := time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC)
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), newTestTrail("older", base)))
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), newTestTrail("newer", base.Add(time.Minute))))
	other := newTestTrail("other-target", base.Add(2*time.Minute))
	other.TargetID = "t-2"
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), other))

	list, err := s.PlayTrails.ListTrailsByTarget(context.Background(), plays.TargetTicket, "t-1")
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "newer", list[0].ID)
	assert.Equal(t, "older", list[1].ID)

	none, err := s.PlayTrails.ListTrailsByTarget(context.Background(), plays.TargetDoc, "t-1")
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestPlayTrailsRepo_LatestInConversation_NewestThereOrNotFound(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	base := time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC)
	for i, id := range []string{"older", "newer", "elsewhere"} {
		tr := newTestTrail(id, base.Add(time.Duration(i)*time.Minute))
		tr.ConversationID = "conv-1"
		if id == "elsewhere" {
			tr.ConversationID = "conv-2"
		}
		require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), tr))
	}

	got, err := s.PlayTrails.LatestTrailInConversation(context.Background(), "conv-1")
	require.NoError(t, err)
	assert.Equal(t, "newer", got.ID)
	_, err = s.PlayTrails.LatestTrailInConversation(context.Background(), "conv-9")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestPlayTrailsRepo_LatestForChoices(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	_, err := s.PlayTrails.LatestTrailForChoices(context.Background(), "u-1", "play-1", "proj-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	base := time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC)
	older := newTestTrail("older", base)
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), older))
	newer := newTestTrail("newer", base.Add(time.Minute))
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), newer))
	someoneElse := newTestTrail("theirs", base.Add(time.Hour))
	someoneElse.StarterID = "u-2"
	require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), someoneElse))

	got, err := s.PlayTrails.LatestTrailForChoices(context.Background(), "u-1", "play-1", "proj-1")
	require.NoError(t, err)
	assert.Equal(t, "newer", got.ID)
}

func TestPlayTrailsRepo_ListActiveByTargets(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	now := time.Now()
	running := newTestTrail("running", now)
	running.State = plays.TrailRunning
	done := newTestTrail("done", now)
	done.TargetID = "t-2"
	done.State = plays.TrailDone
	starting := newTestTrail("starting", now)
	starting.TargetID = "t-3"
	for _, tr := range []*plays.Trail{running, done, starting} {
		require.NoError(t, s.PlayTrails.CreateTrail(context.Background(), tr))
	}

	got, err := s.PlayTrails.ListActiveTrailsByTargets(context.Background(), plays.TargetTicket, []string{"t-1", "t-2", "t-3", "t-4"})
	require.NoError(t, err)
	ids := make([]string, 0, len(got))
	for _, tr := range got {
		ids = append(ids, tr.ID)
	}
	assert.ElementsMatch(t, []string{"running", "starting"}, ids)

	none, err := s.PlayTrails.ListActiveTrailsByTargets(context.Background(), plays.TargetTicket, nil)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestPlayTrailsRepo_ListRunning_SkipsWaitingAndEnded(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	now := time.Now()
	for id, state := range map[string]plays.TrailState{"starting": plays.TrailStarting, "running": plays.TrailRunning, "waiting": plays.TrailWaiting, "done": plays.TrailDone} {
		tr := newTestTrail(id, now)
		tr.State = state
		require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	}

	got, err := s.PlayTrails.ListRunningTrails(t.Context())
	require.NoError(t, err)
	ids := make([]string, 0, len(got))
	for _, tr := range got {
		ids = append(ids, tr.ID)
	}
	assert.ElementsMatch(t, []string{"starting", "running"}, ids)
}

func TestPlayTrailsRepo_ListCut_TakesAWaitingRunOnlyWithAStopOnIt(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	for id, tt := range map[string]struct {
		state   plays.TrailState
		stopped string
	}{
		"starting": {plays.TrailStarting, ""}, "running": {plays.TrailRunning, ""}, "asking": {plays.TrailWaiting, ""},
		"asking, stopped": {plays.TrailWaiting, "stopped by alice"}, "failed": {plays.TrailFailed, "laptop is offline"},
	} {
		tr := newTestTrail(id, time.Now())
		tr.State, tr.LastError = tt.state, tt.stopped
		require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	}
	got, err := s.PlayTrails.ListCutTrails(t.Context())
	require.NoError(t, err)
	ids := make([]string, 0, len(got))
	for _, tr := range got {
		ids = append(ids, tr.ID)
	}
	assert.ElementsMatch(t, []string{"starting", "running", "asking, stopped"}, ids)
}

func TestPlayTrailsRepo_ListWaitingQuestions_CountsAnAnsweredRunOnlyWhileItWaitsForItsComputer(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	yes, since := harness.QuestionAnswer{Answers: map[string]harness.AnswerValue{"q": {Text: "yes"}}}, now.Add(-time.Minute)
	for id, q := range map[string]*plays.TrailQuestion{
		"asked": {AskedAt: now}, "its-turn": {AskedAt: now, Answer: &yes}, "away": {AskedAt: now.Add(-time.Hour), Answer: &yes, WaitsFor: "laptop", WaitsSince: &since},
	} {
		tr := newTestTrail(id, now.Add(-2*time.Hour))
		tr.TargetID, tr.State, tr.Question = "t-"+id, plays.TrailWaiting, q
		require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	}
	got, err := s.PlayTrails.ListWaitingQuestions(t.Context())
	require.NoError(t, err)
	assert.ElementsMatch(t, []plays.WaitingQuestion{{TrailID: "asked", AskedAt: now}, {TrailID: "away", AskedAt: since, WaitsFor: "laptop"}}, got)
}

func TestPlayTrailsRepo_ListRecent_FindsRunsWithAThreadThatAreGoingOrJustEnded(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	now := time.Now()
	for id, tt := range map[string]struct {
		state  plays.TrailState
		thread string
		ago    time.Duration
	}{
		"stopped": {plays.TrailInterrupted, "th-1", time.Minute},
		"unsent":  {plays.TrailInterrupted, "", time.Minute},
		"old":     {plays.TrailInterrupted, "th-1", 2 * time.Hour},
		"failed":  {plays.TrailFailed, "th-1", time.Minute},
		"going":   {plays.TrailRunning, "th-1", 0},
	} {
		tr := newTestTrail(id, now.Add(-3*time.Hour))
		tr.State, tr.HarnessSessionID = tt.state, tt.thread
		if ended := now.Add(-tt.ago); !tt.state.Active() {
			tr.EndedAt = &ended
		}
		require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	}

	got, err := s.PlayTrails.ListRecentTrails(t.Context(), now.Add(-time.Hour))
	require.NoError(t, err)
	ids := make([]string, 0, len(got))
	for _, tr := range got {
		ids = append(ids, tr.ID)
	}
	assert.ElementsMatch(t, []string{"stopped", "failed", "going"}, ids)
}

func TestPlayTrailsRepo_RunningOn_FindsOnlyTheStartersOwnLiveRunOnTheTarget(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	at := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	seed := func(id string, startedAt time.Time, mutate func(*plays.Trail)) {
		tr := newTestTrail(id, startedAt)
		mutate(tr)
		require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	}
	seed("finished", at.Add(4*time.Hour), func(tr *plays.Trail) { tr.State = plays.TrailDone })
	seed("older", at, func(tr *plays.Trail) { tr.State, tr.PlayLabel = plays.TrailRunning, "Older play" })
	seed("newer", at.Add(time.Hour), func(tr *plays.Trail) { tr.State, tr.PlayLabel = plays.TrailStarting, "Newer play" })
	seed("bobs", at.Add(2*time.Hour), func(tr *plays.Trail) { tr.State, tr.StarterID = plays.TrailRunning, "bob" })
	seed("elsewhere", at.Add(3*time.Hour), func(tr *plays.Trail) { tr.State, tr.TargetID = plays.TrailRunning, "t-2" })
	seed("asking", at.Add(5*time.Hour), func(tr *plays.Trail) { tr.State, tr.TargetID = plays.TrailWaiting, "t-3" })

	label, trailID, ok, err := s.PlayTrails.RunningOn(t.Context(), "u-1", "ticket", "t-1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "newer", trailID, "the most recently started live run wins")
	assert.Equal(t, "Newer play", label)

	_, _, ok, err = s.PlayTrails.RunningOn(t.Context(), "carol", "ticket", "t-1")
	require.NoError(t, err)
	assert.False(t, ok, "another person's run never credits the caller")
	_, _, ok, err = s.PlayTrails.RunningOn(t.Context(), "u-1", "ticket", "t-3")
	require.NoError(t, err)
	assert.False(t, ok, "a run stopped on a question is not saving anything")
	_, _, ok, err = s.PlayTrails.RunningOn(t.Context(), "u-1", "doc", "t-1")
	require.NoError(t, err)
	assert.False(t, ok, "the target type is part of the match")
}

func TestPlayTrailsRepo_RunningOn_SeeksTheTargetIndex(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	rows, err := s.db.QueryContext(t.Context(), `EXPLAIN QUERY PLAN SELECT id, play_label FROM play_trails WHERE target_type = 'ticket' AND target_id = 't-1' AND starter_id = 'u-1' AND state IN ('starting', 'running') ORDER BY started_at DESC, id DESC LIMIT 1`)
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
	assert.Contains(t, plan, "idx_play_trails_target", "the lookup reads only the target's own trails")
	assert.NotContains(t, plan, "SCAN play_trails", "a save never scans every trail")
}

// TestPlayTrailsRepo_MemoryReads_KeepTheFirstReadOfEachMemoryOfTheRunsProject: a run's reads list in read order by the
// memory's title now, a repeat or another project's memory writes nothing, a deleted memory keeps its last title, and
// a deleted run takes its reads with it.
func TestPlayTrailsRepo_MemoryReads_KeepTheFirstReadOfEachMemoryOfTheRunsProject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	tr := newTestTrail("tr-1", time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC))
	tr.WorkspaceID, tr.ProjectID = "workspace-default", "project-general"
	require.NoError(t, s.PlayTrails.CreateTrail(ctx, tr))
	build, review, elsewhere := newTestMemory("m-build", "project-general"), newTestMemory("m-review", "project-general"), newTestMemory("m-far", "project-far")
	build.Title, review.Title = "Building a ticket", "Reviewing a change"
	require.NoError(t, s.Projects.Create(ctx, &workspace.Project{ID: "project-far", Name: "Far", Prefix: "FAR", WorkspaceID: "workspace-default"}))
	for _, m := range []*memories.Memory{build, review, elsewhere} {
		require.NoError(t, s.Memories.Create(ctx, m, ""))
	}
	at := time.Date(2026, 9, 17, 9, 5, 0, 0, time.UTC)
	for i, id := range []string{"m-review", "m-build", "m-review", "m-far", "m-missing"} {
		require.NoError(t, s.PlayTrails.RecordMemoryRead(ctx, "tr-1", "project-general", id, at.Add(time.Duration(i)*time.Minute)))
	}

	reads, err := s.PlayTrails.ListMemoryReads(ctx, "tr-1")
	require.NoError(t, err)
	assert.Equal(t, []plays.FoundMemory{{ID: "m-review", Title: "Reviewing a change"}, {ID: "m-build", Title: "Building a ticket"}}, reads)
	last, err := s.Memories.GetByID(ctx, "m-review")
	require.NoError(t, err)
	require.NotNil(t, last.LastReadAt)
	assert.Equal(t, at, *last.LastReadAt, "the first read is the one kept")

	review.Title = "Reviewing a pull request"
	require.NoError(t, s.Memories.Update(ctx, review, "", 0, nil))
	require.NoError(t, s.Memories.Delete(ctx, "m-build"))
	reads, err = s.PlayTrails.ListMemoryReads(ctx, "tr-1")
	require.NoError(t, err)
	assert.Equal(t, []plays.FoundMemory{{ID: "m-review", Title: "Reviewing a pull request"}, {ID: "m-build", Title: "Building a ticket", Deleted: true}}, reads)

	_, err = s.db.ExecContext(ctx, `DELETE FROM play_trails WHERE id = 'tr-1'`)
	require.NoError(t, err)
	reads, err = s.PlayTrails.ListMemoryReads(ctx, "tr-1")
	require.NoError(t, err)
	assert.Empty(t, reads)
}
