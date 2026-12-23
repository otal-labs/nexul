package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartGate_BeforeTheRoutes_ABrowserGetsTheProgressPage(t *testing.T) {
	t.Parallel()
	gate := newStartGate("v0.4.0")
	gate.migrating(12, 71, "")
	req := httptest.NewRequest(http.MethodGet, "/tickets/NEXUL-1", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	rec := httptest.NewRecorder()

	gate.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, "a health check must not take the page for a server that serves")
	assert.Equal(t, "2", rec.Header().Get("Retry-After"))
	assert.Contains(t, rec.Body.String(), "Updating the database: 12 of 71 changes")
	assert.Contains(t, rec.Body.String(), "v0.4.0")
}

func TestStartGate_AChangeThatMovesMuch_IsNamedWithItsSize(t *testing.T) {
	t.Parallel()
	gate := newStartGate("v0.4.0")
	gate.migrating(1, 3, "375 MB of files")
	assert.Equal(t, "Updating the database: 1 of 3 changes. Moving 375 MB of files, which can take a few minutes", gate.now().Step)
	gate.migrating(0, 3, "375 MB of files")
	assert.Contains(t, gate.now().Step, "375 MB of files", "the first change is no copy of the database")
	gate.migrating(2, 3, "")
	assert.Equal(t, "Updating the database: 2 of 3 changes", gate.now().Step)
}

func TestStartPage_BusyBar_GivesWayToReducedMotionAndSlidesOnTransform(t *testing.T) {
	t.Parallel()
	gate := newStartGate("v0.4.0")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept", "text/html")
	rec := httptest.NewRecorder()

	gate.ServeHTTP(rec, req)

	page := rec.Body.String()
	assert.Contains(t, page, " data-busy>", "a plain restart has no count to show")
	assert.NotContains(t, page, "!important", "it outranks the reduced-motion rule, which leaves a still 30% bar")
	assert.Contains(t, page, ".bar[data-busy] .fill{animation:none;width:100%;opacity:0.35}")
	assert.NotRegexp(t, `@keyframes busy\{[^@]*left:`, page, "animating left lays the page out every frame")
}

func TestStartGate_BeforeTheRoutes_AnAPICallGetsTheStepAsJSON(t *testing.T) {
	t.Parallel()
	gate := newStartGate("v0.4.0")
	gate.migrating(0, 71, "")
	req := httptest.NewRequest(http.MethodGet, "/api/starting", nil)
	req.Header.Set("Accept", "text/html") // a page polling its own progress still gets JSON under /api
	rec := httptest.NewRecorder()

	gate.ServeHTTP(rec, req)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	var body struct {
		Code     string    `json:"code"`
		Starting startStep `json:"starting"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "STARTING", body.Code)
	assert.Equal(t, startStep{Version: "v0.4.0", Step: "Saving a copy of the database before updating it", Done: 0, Total: 71}, body.Starting)
}

func TestStartGate_Opened_HandsEveryRequestToTheRoutes(t *testing.T) {
	t.Parallel()
	gate := newStartGate("v0.4.0")
	gate.open(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	rec := httptest.NewRecorder()

	gate.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/starting", nil))

	assert.Equal(t, http.StatusTeapot, rec.Code)
}
