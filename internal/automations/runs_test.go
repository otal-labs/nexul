package automations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

func TestAppendCappedLog_OverCap_Truncates(t *testing.T) {
	buf := strings.Repeat("a", maxRunLogBytes-3)
	got := appendCappedLog(buf, "xxxxxx")
	assert.Len(t, got, maxRunLogBytes)
	assert.Equal(t, buf+"xxx", got)
}

func TestAppendCappedLog_AlreadyAtCap_DiscardsChunk(t *testing.T) {
	buf := strings.Repeat("a", maxRunLogBytes)
	got := appendCappedLog(buf, "more")
	assert.Equal(t, buf, got)
}

func TestRunsService_ListByAutomation_NoPermission_ReturnsForbidden(t *testing.T) {
	svc := NewRunsService(newFakeRunsRepo(), runsAutomations(), newFakePerm(nil))
	_, err := svc.ListByAutomation(context.Background(), "u1", "a1", false, 10)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestRunsService_ListByAutomation_EmptyActor_ReturnsUnauthorized(t *testing.T) {
	svc := NewRunsService(newFakeRunsRepo(), runsAutomations(), allowAll("u1"))
	_, err := svc.ListByAutomation(context.Background(), "", "a1", false, 10)
	require.ErrorIs(t, err, apperrs.ErrUnauthorized)
}

func TestRunsService_ListByAutomation_ReturnsOnlyMatchingAutomation(t *testing.T) {
	repo := newFakeRunsRepo()
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "r1", AutomationID: "a1", CreatedAt: time.Now()}))
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "r2", AutomationID: "a2", CreatedAt: time.Now()}))

	svc := NewRunsService(repo, runsAutomations(), allowAll("u1"))
	runs, err := svc.ListByAutomation(context.Background(), "u1", "a1", false, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, "r1", runs[0].ID)
}

func TestRunsService_Get_NoPermission_ReturnsForbidden(t *testing.T) {
	svc := NewRunsService(newFakeRunsRepo(), runsAutomations(), newFakePerm(nil))
	_, err := svc.Get(context.Background(), "u1", "a1", "r1")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestRunsService_Get_UnknownRun_ReturnsNotFound(t *testing.T) {
	svc := NewRunsService(newFakeRunsRepo(), runsAutomations(), allowAll("u1"))
	_, err := svc.Get(context.Background(), "u1", "a1", "missing")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestRunsService_Get_WrongAutomation_ReturnsNotFound(t *testing.T) {
	repo := newFakeRunsRepo()
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "r1", AutomationID: "a1"}))

	svc := NewRunsService(repo, runsAutomations(), allowAll("u1"))
	_, err := svc.Get(context.Background(), "u1", "a2", "r1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestRunsService_Cleanup_DeletesOldRuns(t *testing.T) {
	repo := newFakeRunsRepo()
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "old", AutomationID: "a1", CreatedAt: time.Now().Add(-40 * 24 * time.Hour)}))
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "new", AutomationID: "a1", CreatedAt: time.Now()}))

	svc := NewRunsService(repo, runsAutomations(), allowAll("u1"))
	n, err := svc.Cleanup(context.Background(), 30*24*time.Hour)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	_, err = repo.Get(context.Background(), "old")
	require.Error(t, err)
	_, err = repo.Get(context.Background(), "new")
	require.NoError(t, err)
}

func TestRunsService_Cleanup_DeletesInBatchesUntilNoneIsLeft(t *testing.T) {
	repo := newFakeRunsRepo()
	old := time.Now().Add(-40 * 24 * time.Hour)
	for i := range 2*cleanupBatch + 1 {
		require.NoError(t, repo.Create(context.Background(), &Run{ID: fmt.Sprintf("r%d", i), AutomationID: "a1", CreatedAt: old}))
	}

	svc := NewRunsService(repo, runsAutomations(), allowAll("u1"))
	n, err := svc.Cleanup(context.Background(), 30*24*time.Hour)
	require.NoError(t, err)
	assert.Equal(t, int64(2*cleanupBatch+1), n)
	left, err := repo.ListByAutomation(context.Background(), "a1", 10)
	require.NoError(t, err)
	assert.Empty(t, left)
}

// stepsRuns hands back fixed steps for any event.
type stepsRuns struct {
	*fakeRunsRepo
	steps []Step
}

func (s stepsRuns) ListSteps(context.Context, string, string) ([]Step, error) { return s.steps, nil }

// A run read before its logs were masked on the way in, and every step result, come out masked.
func TestRunsService_Get_MasksSecretsInLogsErrorsAndSteps(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a", 36)
	repo := stepsRuns{fakeRunsRepo: newFakeRunsRepo(), steps: []Step{
		{Name: "fetch", Status: StepDone, Result: json.RawMessage(`{"token":"` + secret + `","n":1}`)},
		{Name: "count", Status: StepDone, Result: json.RawMessage(`2`)},
		{Name: "flaky", Status: StepFailed, Error: "refused " + secret},
	}}
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "r1", AutomationID: "a1", Logs: "using " + secret, Error: "denied " + secret}))

	run, err := NewRunsService(repo, runsAutomations(), allowAll("u1")).Get(context.Background(), "u1", "a1", "r1")
	require.NoError(t, err)
	raw, err := json.Marshal(run)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), secret)
	assert.Contains(t, run.Logs, "using ")
	var result map[string]any
	require.NoError(t, json.Unmarshal(run.Steps[0].Result, &result), "a masked result is still JSON")
	assert.InDelta(t, 1, result["n"], 0)
	assert.JSONEq(t, `2`, string(run.Steps[1].Result))
}

func TestRunCleanupLoop_StopsOnContextCancel(t *testing.T) {
	svc := NewRunsService(newFakeRunsRepo(), runsAutomations(), allowAll("u1"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunCleanupLoop(ctx, svc, time.Hour, 5*time.Millisecond, testLogger())
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cleanup loop did not stop on context cancel")
	}
}

func TestRunCleanupLoop_DeletesOnTick(t *testing.T) {
	repo := newFakeRunsRepo()
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "old", AutomationID: "a1", CreatedAt: time.Now().Add(-40 * 24 * time.Hour)}))
	svc := NewRunsService(repo, runsAutomations(), allowAll("u1"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go RunCleanupLoop(ctx, svc, 30*24*time.Hour, 5*time.Millisecond, testLogger())

	require.Eventually(t, func() bool {
		_, err := repo.Get(context.Background(), "old")
		return errors.Is(err, apperrs.ErrNotFound)
	}, 2*time.Second, 5*time.Millisecond)
}

func withActor(r *http.Request, id string) *http.Request {
	return r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: id}))
}

func TestRunsHandler_List_ReturnsRuns(t *testing.T) {
	repo := newFakeRunsRepo()
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "r1", AutomationID: "a1", Outcome: RunOutcomeSuccess, DurationMS: 42, CreatedAt: time.Now()}))
	h := NewRunsHandler(NewRunsService(repo, runsAutomations(), allowAll("u1")))

	req := withActor(httptest.NewRequest(http.MethodGet, "/api/automations/a1/runs", nil), "u1")
	req.SetPathValue("id", "a1")
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	// The web reads snake_case keys (web/src/models/AutomationRun.tsx), so decode the wire shape, not the Go struct.
	var runs []map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runs))
	require.Len(t, runs, 1)
	assert.Equal(t, "r1", runs[0]["id"])
	assert.Equal(t, "a1", runs[0]["automation_id"])
	assert.Equal(t, string(RunOutcomeSuccess), runs[0]["outcome"])
	assert.InDelta(t, 42, runs[0]["duration_ms"], 0)
}

func TestRunsHandler_List_OutcomeFailed_ReturnsFailuresAndCrashes(t *testing.T) {
	repo := newFakeRunsRepo()
	for id, outcome := range map[string]RunOutcome{"ok": RunOutcomeSuccess, "failed": RunOutcomeFailure, "crashed": RunOutcomeCrash} {
		require.NoError(t, repo.Create(context.Background(), &Run{ID: id, AutomationID: "a1", Outcome: outcome, CreatedAt: time.Now()}))
	}
	h := NewRunsHandler(NewRunsService(repo, runsAutomations(), allowAll("u1")))

	req := withActor(httptest.NewRequest(http.MethodGet, "/api/automations/a1/runs?outcome=failed", nil), "u1")
	req.SetPathValue("id", "a1")
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var runs []Run
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runs))
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	assert.ElementsMatch(t, []string{"failed", "crashed"}, ids)
}

func TestRunsHandler_List_UnknownOutcome_ReturnsBadRequest(t *testing.T) {
	h := NewRunsHandler(NewRunsService(newFakeRunsRepo(), runsAutomations(), allowAll("u1")))

	req := withActor(httptest.NewRequest(http.MethodGet, "/api/automations/a1/runs?outcome=success", nil), "u1")
	req.SetPathValue("id", "a1")
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestRunsHandler_Get_Found_ReturnsRun(t *testing.T) {
	repo := newFakeRunsRepo()
	require.NoError(t, repo.Create(context.Background(), &Run{ID: "r1", AutomationID: "a1", Logs: "log line"}))
	h := NewRunsHandler(NewRunsService(repo, runsAutomations(), allowAll("u1")))

	req := withActor(httptest.NewRequest(http.MethodGet, "/api/automations/a1/runs/r1", nil), "u1")
	req.SetPathValue("id", "a1")
	req.SetPathValue("runID", "r1")
	rec := httptest.NewRecorder()
	h.Routes().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	var run Run
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &run))
	assert.Equal(t, "log line", run.Logs)
}

func TestRunsHandler_List_DefaultAndCustomLimit(t *testing.T) {
	repo := newFakeRunsRepo()
	for i := 0; i < paging.MaxLimit+1; i++ {
		require.NoError(t, repo.Create(context.Background(), &Run{ID: fmt.Sprintf("r%d", i), AutomationID: "a1", CreatedAt: time.Now()}))
	}
	h := NewRunsHandler(NewRunsService(repo, runsAutomations(), allowAll("u1")))

	for name, tc := range map[string]struct {
		query string
		want  int
	}{
		"no limit takes the default":        {"", paging.DefaultLimit},
		"custom limit":                      {"?limit=2", 2},
		"a huge limit reads the shared max": {"?limit=1000000", paging.MaxLimit},
	} {
		t.Run(name, func(t *testing.T) {
			req := withActor(httptest.NewRequest(http.MethodGet, "/api/automations/a1/runs"+tc.query, nil), "u1")
			req.SetPathValue("id", "a1")
			rec := httptest.NewRecorder()
			h.Routes().ServeHTTP(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			var runs []Run
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &runs))
			assert.Len(t, runs, tc.want)
		})
	}
}

// runsAutomations holds the automations a1 and a2 the run tests read, both in ws-1.
func runsAutomations() *fakeRepo {
	repo := newFakeRepo()
	for _, id := range []string{"a1", "a2"} {
		repo.rows[id] = &Automation{ID: id, WorkspaceID: "ws-1"}
	}
	return repo
}

func TestValidateStep_RefusesWhatTheCapsDoNotAllow(t *testing.T) {
	ok := Step{Name: "post", Status: StepDone, Result: json.RawMessage(`{}`)}
	require.NoError(t, validateStep(ok))
	for name, bad := range map[string]Step{
		"no name":      {Status: StepDone},
		"long name":    {Name: strings.Repeat("x", maxStepNameLength+1), Status: StepDone},
		"big result":   {Name: "post", Status: StepDone, Result: json.RawMessage(`"` + strings.Repeat("x", maxStepResult) + `"`)},
		"no status":    {Name: "post"},
		"other status": {Name: "post", Status: "running"},
	} {
		assert.ErrorIs(t, validateStep(bad), apperrs.ErrInvalid, name)
	}
}
