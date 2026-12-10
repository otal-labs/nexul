package secretscan_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/secretscan"
)

// TestHandler_TheRoutesReachTheUseCases: a body that is no JSON is refused before anything changes, a dismissal
// without a reason is a 400, and the list reads owner, repo and dismissed from the query.
func TestHandler_TheRoutesReachTheUseCases(t *testing.T) {
	f := newScan(t, 1)
	h := secretscan.NewHandler(f.svc).Routes()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		return rec
	}
	assert.Equal(t, http.StatusBadRequest, call(http.MethodPut, "/api/projects/project-general/secret-scans", "{").Code)
	require.Equal(t, http.StatusOK, call(http.MethodPut, "/api/projects/project-general/secret-scans", `{"owner":"acme","repo":"app","enabled":true}`).Code)
	f.diffs.diffs = []secretscan.FileDiff{{Path: "app.env", Patch: "@@ -0,0 +1 @@\n+GH=" + fakeGitHub}}
	require.NoError(t, f.svc.Scan(t.Context(), push))

	var page struct {
		Items []secretscan.Finding `json:"items"`
		Total int                  `json:"total"`
	}
	rec := call(http.MethodGet, "/api/projects/project-general/secret-findings?owner=acme&repo=app", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	id := page.Items[0].ID

	assert.Equal(t, http.StatusBadRequest, call(http.MethodPost, "/api/projects/project-general/secret-findings/"+id+"/dismiss", `{"reason":""}`).Code)
	require.Equal(t, http.StatusOK, call(http.MethodPost, "/api/projects/project-general/secret-findings/"+id+"/dismiss", `{"reason":"a fixture"}`).Code)
	require.NoError(t, json.Unmarshal(call(http.MethodGet, "/api/projects/project-general/secret-findings?owner=acme&repo=app&dismissed=true", "").Body.Bytes(), &page))
	assert.Equal(t, 1, page.Total, "a dismissed finding is listed when asked")
	require.Equal(t, http.StatusOK, call(http.MethodDelete, "/api/projects/project-general/secret-findings/"+id+"/dismiss", "").Code)

	var scans []secretscan.Setting
	require.NoError(t, json.Unmarshal(call(http.MethodGet, "/api/projects/project-general/secret-scans", "").Body.Bytes(), &scans))
	require.Len(t, scans, 1)
	assert.Equal(t, 1, *scans[0].Open)
}
