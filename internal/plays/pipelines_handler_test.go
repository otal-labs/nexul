package plays_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/plays"
)

func pipelineRun(t *testing.T, body []byte) *plays.PipelineRun {
	t.Helper()
	var out struct {
		Run *plays.PipelineRun `json:"run"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	return out.Run
}

// TestPipelineHandler_ATokenStartsAndDecidesNothing also holds each broken body to a 400 that changes nothing.
func TestPipelineHandler_ATokenStartsAndDecidesNothing(t *testing.T) {
	t.Parallel()
	p := newPipelineRig(t)
	h := plays.NewRunHandler(p.Runner, nil).Routes()
	const runs = "/api/plays/pipeline-runs"
	start := fmt.Sprintf(`{"pipeline_id":%q,"ticket_id":"t-1","rev":%d}`, p.pipeline.ID, p.pipeline.Rev)

	assert.Equal(t, http.StatusForbidden, call(t, h, dev, false, http.MethodPost, runs, start).Code)
	assert.Equal(t, http.StatusBadRequest, call(t, h, dev, true, http.MethodPost, runs, `{`).Code)
	assert.Equal(t, http.StatusConflict, call(t, h, dev, true, http.MethodPost, runs, fmt.Sprintf(`{"pipeline_id":%q,"ticket_id":"t-1","rev":99}`, p.pipeline.ID)).Code, "not the list they read")
	rec := call(t, h, dev, true, http.MethodGet, runs+"?ticket_id=t-1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"run":null}`, rec.Body.String())

	rec = call(t, h, dev, true, http.MethodPost, runs, start)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	run := pipelineRun(t, rec.Body.Bytes())
	p.dispatch(t)
	p.finish(t, plays.TrailDone, "")
	waiting := p.now(t)
	require.Equal(t, plays.PipelineWaiting, waiting.State)
	at := runs + "/" + run.ID
	approve := fmt.Sprintf(`{"approve":true,"rev":%d}`, waiting.Rev)
	for _, act := range []string{"/decision", "/resume", "/cancel"} {
		assert.Equal(t, http.StatusForbidden, call(t, h, dev, false, http.MethodPost, at+act, approve).Code, act)
	}
	assert.Equal(t, http.StatusBadRequest, call(t, h, dev, true, http.MethodPost, at+"/decision", `{`).Code)
	assert.Equal(t, waiting.Rev, p.now(t).Rev, "nothing refused moved it")

	rec = call(t, h, dev, true, http.MethodPost, at+"/decision", approve)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, 2, pipelineRun(t, rec.Body.Bytes()).Step)
	assert.Equal(t, http.StatusConflict, call(t, h, dev, true, http.MethodPost, at+"/resume", "").Code, "it is not stopped")
	rec = call(t, h, dev, true, http.MethodPost, at+"/cancel", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, plays.PipelineCancelled, pipelineRun(t, rec.Body.Bytes()).State)
	assert.Equal(t, http.StatusNotFound, call(t, h, dev, true, http.MethodPost, runs+"/none/cancel", "").Code)
}

func TestPipelineHandler_SavesListsAndDeletes(t *testing.T) {
	t.Parallel()
	p := newPipelineRig(t)
	h := plays.NewRunHandler(p.Runner, nil).Routes()
	const at = "/api/plays/pipelines"
	body := func(name string) string {
		return fmt.Sprintf(`{"workspace_id":%q,"name":%q,"steps":[{"kind":"play","play_id":%q}]}`, ws, name, p.plan.ID)
	}
	names := func() []string {
		rec := call(t, h, dev, true, http.MethodGet, at+"?workspace_id="+ws, "")
		require.Equal(t, http.StatusOK, rec.Code)
		var out struct {
			Pipelines []plays.Pipeline `json:"pipelines"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		var got []string
		for _, l := range out.Pipelines {
			got = append(got, l.Name)
		}
		return got
	}

	rec := call(t, h, dev, true, http.MethodPost, at, body("Plan only"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var saved plays.Pipeline
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))
	assert.Equal(t, http.StatusBadRequest, call(t, h, dev, true, http.MethodPost, at, `{`).Code)
	assert.Equal(t, http.StatusForbidden, call(t, h, tester, true, http.MethodPut, at+"/"+saved.ID, body("Mine")).Code)
	assert.ElementsMatch(t, []string{"Ship it", "Plan only"}, names())
	require.Equal(t, http.StatusOK, call(t, h, dev, true, http.MethodPut, at+"/"+saved.ID, body("Just plan")).Code)
	assert.ElementsMatch(t, []string{"Ship it", "Just plan"}, names())

	assert.Equal(t, http.StatusForbidden, call(t, h, tester, true, http.MethodDelete, at+"/"+saved.ID, "").Code)
	assert.Equal(t, http.StatusNoContent, call(t, h, dev, true, http.MethodDelete, at+"/"+saved.ID, "").Code)
	assert.Equal(t, http.StatusNotFound, call(t, h, dev, true, http.MethodDelete, at+"/"+saved.ID, "").Code)
	assert.Equal(t, []string{"Ship it"}, names())
}
