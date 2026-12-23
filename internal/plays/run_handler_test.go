package plays

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

func TestRunHandler_Run_Accepted(t *testing.T) {
	f := newRunnerFixture()
	h := NewRunHandler(f.runner, nil).Routes()
	rec := do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run",
		`{"target_type":"ticket","target_id":"t-1","memory_ids":["m-pick"],"custom_instructions":"go"}`, starter)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	<-f.turns.done

	var tr Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tr))
	assert.Equal(t, TrailStarting, tr.State)
	assert.Equal(t, ViaWeb, tr.Via)
	assert.Equal(t, []string{alwaysMem, pickedMem}, tr.SelectedMemoryIDs)
}

func TestRunHandler_Run_HarnessChoicePassesThrough(t *testing.T) {
	f := newRunnerFixture()
	f.harness.resolved = HarnessChoice{ComputerID: "c-resolved", Provider: "claude", Model: "sonnet-5"}
	h := NewRunHandler(f.runner, nil).Routes()
	rec := do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run",
		`{"target_type":"ticket","target_id":"t-1","computer_id":"c-picked","provider":"claude","model":"sonnet-5"}`, starter)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	<-f.turns.done

	assert.Equal(t, HarnessChoice{ComputerID: "c-picked", Provider: "claude", Model: "sonnet-5"}, f.harness.lastChoice)
	var tr Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tr))
	assert.Equal(t, "c-resolved", tr.ComputerID)
	assert.Equal(t, "claude", tr.Provider)
	assert.Equal(t, "sonnet-5", tr.Model)
}

func TestRunHandler_Run_Errors(t *testing.T) {
	tests := []struct {
		name string
		body string
		user string
		want int
	}{
		{"malformed body", `{`, starter, http.StatusBadRequest},
		{"no actor", `{"target_type":"ticket","target_id":"t-1"}`, "", http.StatusUnauthorized},
		{"wrong stage", `{"target_type":"ticket","target_id":"t-backlog"}`, starter, http.StatusBadRequest},
		{"a play the caller can't see", `{"target_type":"ticket","target_id":"t-1"}`, "stranger", http.StatusNotFound},
		{"unknown ticket", `{"target_type":"ticket","target_id":"nope"}`, starter, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture()
			rec := do(t, NewRunHandler(f.runner, nil).Routes(), http.MethodPost, "/api/plays/"+fixPlayID+"/run", tt.body, tt.user)
			assert.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}

func TestRunHandler_Stop(t *testing.T) {
	f := newRunnerFixture()
	h := NewRunHandler(f.runner, nil).Routes()
	rec := do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run", `{"target_type":"ticket","target_id":"t-1"}`, starter)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	<-f.turns.done
	var tr Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tr))
	releaseUnheldTurn(f, tr.ID)

	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/stop", "", "stranger").Code)
	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodPost, "/api/plays/runs/missing/stop", "", starter).Code)

	rec = do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/stop", "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var stopped Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stopped))
	assert.Equal(t, TrailInterrupted, stopped.State)

	assert.Equal(t, http.StatusConflict, do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/stop", "", starter).Code)
}

func TestRunHandler_Run_SecondRun_Conflicts(t *testing.T) {
	f := newRunnerFixture()
	h := NewRunHandler(f.runner, nil).Routes()
	body := `{"target_type":"ticket","target_id":"t-1"}`
	require.Equal(t, http.StatusAccepted, do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run", body, starter).Code)
	<-f.turns.done
	rec := do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run", body, starter)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "a run is in progress")
}

func TestRunHandler_GetAndList(t *testing.T) {
	f := newRunnerFixture()
	seededTrail(f, "tr-1", TargetTicket, ticketID, fixedNow)
	h := NewRunHandler(f.runner, nil).Routes()

	rec := do(t, h, http.MethodGet, "/api/plays/runs/tr-1", "", starter)
	require.Equal(t, http.StatusOK, rec.Code)
	var tr Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tr))
	assert.Equal(t, "tr-1", tr.ID)

	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodGet, "/api/plays/runs/missing", "", starter).Code)
	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodGet, "/api/plays/runs/tr-1", "", "stranger").Code)

	rec = do(t, h, http.MethodGet, "/api/plays/runs?target_type=ticket&target_id="+ticketID, "", starter)
	require.Equal(t, http.StatusOK, rec.Code)
	var list []Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	assert.Len(t, list, 1)

	assert.Equal(t, http.StatusBadRequest, do(t, h, http.MethodGet, "/api/plays/runs?target_type=column&target_id=x", "", starter).Code)
}

func TestRunHandler_List_LastStep_KeepsEachRunsNewestStepOnly(t *testing.T) {
	f := newRunnerFixture()
	tr := seededTrail(f, "tr-1", TargetTicket, ticketID, fixedNow)
	steps := []ActivityEntry{{Kind: ActivityNote, Summary: "Read main.go"}, {Kind: ActivityNote, Summary: "go test"}, {Kind: ActivityNote, Summary: "Opened the PR"}}
	tr.Activity = steps
	require.NoError(t, f.trails.UpdateTrail(t.Context(), tr))
	h := NewRunHandler(f.runner, nil).Routes()
	summaries := func(path string) []string {
		rec := do(t, h, http.MethodGet, path, "", starter)
		require.Equal(t, http.StatusOK, rec.Code)
		var list []Trail
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
		require.Len(t, list, 1)
		var out []string
		for _, e := range list[0].Activity {
			out = append(out, e.Summary)
		}
		return out
	}

	assert.Equal(t, []string{"Opened the PR"}, summaries("/api/plays/runs?target_type=ticket&steps=last&target_id="+ticketID))
	assert.Equal(t, []string{"Read main.go", "go test", "Opened the PR"}, summaries("/api/plays/runs?target_type=ticket&target_id="+ticketID),
		"the full list still carries every step, so trimming never reached the stored trail")
}

func TestRunHandler_PlayRuns_PagesThePlaysRunsWithTheirNewestStep(t *testing.T) {
	f := newRunnerFixture()
	f.perm.projects = []string{projectID}
	for i, id := range []string{"tr-1", "tr-2", "tr-3"} {
		tr := seededTrail(f, id, TargetTicket, ticketID, fixedNow.Add(time.Duration(i)*time.Minute))
		tr.Activity = []ActivityEntry{{Kind: ActivityNote, Summary: "Read main.go"}, {Kind: ActivityNote, Summary: "Opened the PR"}}
		if id == "tr-1" {
			tr.State = TrailWaiting
		}
		require.NoError(t, f.trails.UpdateTrail(t.Context(), tr))
	}
	h := NewRunHandler(f.runner, nil).Routes()
	page := func(query string) playRunsPage {
		rec := do(t, h, http.MethodGet, "/api/plays/runs?play_id="+fixPlayID+query, "", starter)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var p playRunsPage
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &p))
		return p
	}

	got := page("&limit=2&offset=1")
	assert.Equal(t, 3, got.Total)
	require.Len(t, got.Items, 2)
	assert.Equal(t, []string{"tr-2", "tr-1"}, []string{got.Items[0].ID, got.Items[1].ID})
	assert.Len(t, got.Items[0].Activity, 1, "a row shows only the newest step")

	waiting := page("&state=waiting")
	assert.Equal(t, 1, waiting.Total)
	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodGet, "/api/plays/runs?play_id="+fixPlayID, "", "stranger").Code)
}

func TestRunHandler_LatestChoices(t *testing.T) {
	f := newRunnerFixture()
	seededTrail(f, "tr-1", TargetTicket, ticketID, fixedNow)
	h := NewRunHandler(f.runner, nil).Routes()

	rec := do(t, h, http.MethodGet, "/api/plays/latest-choices?play_id="+fixPlayID+"&project_id="+projectID, "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var c Choices
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &c))
	assert.Equal(t, Choices{MemoryIDs: []string{alwaysMem}, ComputerID: "comp-tr-1", ModelOptions: []harness.OptionSetting{}}, c)

	assert.Equal(t, http.StatusBadRequest, do(t, h, http.MethodGet, "/api/plays/latest-choices?play_id="+fixPlayID, "", starter).Code)
	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodGet, "/api/plays/latest-choices?play_id="+fixPlayID+"&project_id="+projectID, "", "stranger").Code)
}

func TestRunHandler_Active(t *testing.T) {
	f := newRunnerFixture()
	h := NewRunHandler(f.runner, nil).Routes()
	rec := do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run", `{"target_type":"ticket","target_id":"t-1"}`, starter)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	<-f.turns.done
	var tr Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tr))

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=ticket&target_ids=t-1,t-2,", "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Active     map[string]string    `json:"active"`
		Waiting    map[string]string    `json:"waiting"`
		Started    map[string]time.Time `json:"started"`
		PlayLabels map[string]string    `json:"play_labels"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, map[string]string{"t-1": tr.ID}, body.Active)
	require.NotEmpty(t, tr.PlayLabel)
	assert.Equal(t, map[string]string{"t-1": tr.PlayLabel}, body.PlayLabels, "the card names the play acting on its ticket")
	assert.Empty(t, body.Waiting)
	assert.True(t, tr.StartedAt.Equal(body.Started["t-1"]), "the board times the run from its start")

	waiting := &Trail{ID: "tr-wait", WorkspaceID: workspaceID, PlayID: fixPlayID, TargetType: TargetTicket, TargetID: "t-2", ProjectID: projectID,
		StarterID: starter, State: TrailWaiting, StartedAt: fixedNow}
	require.NoError(t, f.trails.CreateTrail(t.Context(), waiting))
	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?ticket_ids=t-1,t-2,", "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body.Active, body.Waiting = nil, nil
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, map[string]string{"t-1": tr.ID, "t-2": "tr-wait"}, body.Active)
	assert.Equal(t, map[string]string{"t-2": "tr-wait"}, body.Waiting, "a run stopped on a question stays active and is also listed as waiting")

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?ticket_ids=", "", starter)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"active":{},"waiting":{},"started":{},"queued":{},"background":{},"background_since":{},"play_labels":{}}`, rec.Body.String())

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=ticket&target_ids=t-1", "", "stranger")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"active":{},"waiting":{},"started":{},"queued":{},"background":{},"background_since":{},"play_labels":{}}`, rec.Body.String(), "a caller without plays:read sees no trail rather than an error")

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=ticket", "", starter)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"active":{},"waiting":{},"started":{},"queued":{},"background":{},"background_since":{},"play_labels":{}}`, rec.Body.String())

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=doc&target_ids=t-1", "", starter)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"active":{},"waiting":{},"started":{},"queued":{},"background":{},"background_since":{},"play_labels":{}}`, rec.Body.String(), "a ticket's run is not reported for a doc with the same id")

	assert.Equal(t, http.StatusBadRequest, do(t, h, http.MethodGet, "/api/plays/runs/active?target_ids=t-1", "", starter).Code)
}

func TestRunHandler_Running_CountsEachWorkspacesRunsTheCallerCanRead(t *testing.T) {
	f := newRunnerFixture()
	h := NewRunHandler(f.runner, nil).Routes()
	seed := func(id, ws, project string, state TrailState) {
		require.NoError(t, f.trails.CreateTrail(t.Context(), &Trail{ID: id, WorkspaceID: ws, PlayID: fixPlayID, TargetType: TargetTicket,
			TargetID: id, ProjectID: project, StarterID: "someone", State: state, StartedAt: fixedNow}))
	}
	seed("tr-1", workspaceID, projectID, TrailRunning)
	seed("tr-2", workspaceID, projectID, TrailStarting)
	seed("tr-3", foreignWS, foreignPrj, TrailRunning)
	seed("tr-waiting", workspaceID, projectID, TrailWaiting)
	seed("tr-done", workspaceID, projectID, TrailDone)
	seed("tr-hidden", workspaceID, otherProj, TrailRunning)
	f.perm.hideProject(starter, otherProj)
	f.perm.projects = append(f.perm.projects, foreignPrj)

	rec := do(t, h, http.MethodGet, "/api/plays/runs/running", "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"workspaces":{"workspace-1":2,"ws-2":1}}`, rec.Body.String(), "a waiting or finished run is not counted, nor one on a project the caller cannot open")

	rec = do(t, h, http.MethodGet, "/api/plays/runs/running", "", "stranger")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"workspaces":{}}`, rec.Body.String(), "a caller without plays:read sees no count rather than an error")

	f.trails.listErr = errors.New("disk gone")
	assert.Equal(t, http.StatusInternalServerError, do(t, h, http.MethodGet, "/api/plays/runs/running", "", starter).Code)
}

func TestRunHandler_Answer(t *testing.T) {
	f := heldFixture(t)
	h := NewRunHandler(f.runner, nil).Routes()
	rec := do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run", `{"target_type":"ticket","target_id":"t-1"}`, starter)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	<-f.turns.done
	var tr Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tr))
	obs := f.turns.last().Observer
	obs.OnStarted("sess-1")

	body := `{"answers":{"q1":{"selected":["Yes"]}}}`
	assert.Equal(t, http.StatusConflict, do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/answer", body, starter).Code, "nothing asked yet")
	obs.OnQuestion(askedQuestion())
	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/answer", body, "stranger").Code)
	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodPost, "/api/plays/runs/missing/answer", body, starter).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/answer", `{`, starter).Code)
	token := &identity.Actor{ID: starter}
	assert.Equal(t, http.StatusForbidden, doAs(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/answer", body, token).Code,
		"a token, the run's own included, never answers")
	viewingAs := &identity.Actor{ID: starter, Session: true, Viewer: &identity.ViewerRef{ID: "an-admin", WorkspaceID: workspaceID}}
	assert.Equal(t, http.StatusForbidden, doAs(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/answer", body, viewingAs).Code,
		"someone viewing Nexul as the starter never answers as them")

	behind := do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/answer", `{"request_id":"req-0","answers":{"q1":{"selected":["Yes"]}}}`, starter)
	assert.Equal(t, http.StatusConflict, behind.Code, "a page that still shows the question before")
	assert.Contains(t, behind.Body.String(), "the agent is asking something else by now")

	rec = do(t, h, http.MethodPost, "/api/plays/runs/"+tr.ID+"/answer", body, starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var answered Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answered))
	assert.Equal(t, TrailRunning, answered.State)
	require.NotNil(t, answered.Question)
	assert.Equal(t, []string{"Yes"}, answered.Question.Answer.Answers["q1"].Selected)
}

func TestRunHandler_Continue(t *testing.T) {
	f := newRunnerFixture()
	h := NewRunHandler(f.runner, nil).Routes()
	trail := endedRun(t, f)
	path := "/api/plays/runs/" + trail.ID + "/continue"

	assert.Equal(t, http.StatusBadRequest, do(t, h, http.MethodPost, path, `{`, starter).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, h, http.MethodPost, path, `{"message":" "}`, starter).Code)
	assert.Equal(t, http.StatusNotFound, do(t, h, http.MethodPost, path, `{"message":"more"}`, "stranger").Code)

	recs := make(chan *httptest.ResponseRecorder, 1)
	go func() { recs <- do(t, h, http.MethodPost, path, `{"message":"Keep two threads."}`, starter) }()
	<-f.turns.done
	f.turns.last().Observer.OnStarted("th-1")
	rec := <-recs
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	var got Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, trail.ID, got.ID)
	assert.Equal(t, TrailRunning, got.State)
}

// fakeProjectTargets lists one project's targets; any other project is refused the way a project the caller cannot read is.
type fakeProjectTargets struct {
	projectID string
	ids       []string
}

func (f fakeProjectTargets) TargetsIn(_ context.Context, _ TargetType, projectID string, ids []string) ([]string, error) {
	if projectID != f.projectID {
		return nil, apperrs.ErrForbidden
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !slices.Contains(f.ids, id) }), nil
}

func TestRunHandler_Active_ByProject(t *testing.T) {
	f := newRunnerFixture()
	h := NewRunHandler(f.runner, fakeProjectTargets{projectID: projectID, ids: []string{"t-1", "t-2"}}).Routes()
	rec := do(t, h, http.MethodPost, "/api/plays/"+fixPlayID+"/run", `{"target_type":"ticket","target_id":"t-1"}`, starter)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	<-f.turns.done
	var tr Trail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tr))

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=ticket&project_id="+projectID, "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Active map[string]string `json:"active"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, map[string]string{"t-1": tr.ID}, body.Active)

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=ticket&project_id="+projectID, "", "stranger")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"active":{},"waiting":{},"started":{},"queued":{},"background":{},"background_since":{},"play_labels":{}}`, rec.Body.String(), "each run is still checked against plays:read")

	assert.Equal(t, http.StatusForbidden, do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=ticket&project_id=proj-other", "", starter).Code)
}

// fakeBackground reports background work on the tickets it holds.
type fakeBackground map[string]time.Time

func (f fakeBackground) BackgroundTickets() map[string]time.Time { return maps.Clone(f) }

func TestRunHandler_Active_BackgroundWork_OnlyOnTheProjectsReadableTickets(t *testing.T) {
	f := newRunnerFixture()
	since := time.Date(2026, 11, 19, 9, 30, 0, 0, time.UTC)
	f.runner.background = fakeBackground{"t-1": since, "t-3": since}
	h := NewRunHandler(f.runner, fakeProjectTargets{projectID: projectID, ids: []string{"t-1", "t-2"}}).Routes()

	rec := do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=ticket&target_ids=t-3&project_id="+projectID, "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Background      map[string]bool      `json:"background"`
		BackgroundSince map[string]time.Time `json:"background_since"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, map[string]bool{"t-1": true}, body.Background, "a ticket named by id alone was never checked readable")
	assert.Equal(t, map[string]time.Time{"t-1": since}, body.BackgroundSince, "the card times the work from when it started")

	rec = do(t, h, http.MethodGet, "/api/plays/runs/active?target_type=doc&project_id="+projectID, "", starter)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var docs struct {
		Background map[string]bool `json:"background"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &docs))
	assert.Empty(t, docs.Background, "only a ticket thread shows background work")
}
