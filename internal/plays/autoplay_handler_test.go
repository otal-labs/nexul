package plays

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandler_AutoPlaysRoundTrip(t *testing.T) {
	s, _, ps := autoPlayFixture(t)
	routes := NewHandler(s).Routes()
	base := "/api/workspaces/" + workspaceID + "/plays/" + ps[TypeTicket].ID + "/auto-plays"

	rec := do(t, routes, http.MethodPost, base, `{"enabled":true,"moment":"ticket.created"}`, "editor")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created AutoPlay
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	assert.False(t, created.Enabled, "a create starts off whatever enabled says")

	rec = do(t, routes, http.MethodPatch, base+"/"+created.ID, `{"enabled":true,"moment":"ticket.unblocked"}`, "editor")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = do(t, routes, http.MethodGet, base, "", "editor")
	require.Equal(t, http.StatusOK, rec.Code)
	var list []AutoPlay
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list, 1)
	assert.True(t, list[0].Enabled)
	assert.Equal(t, MomentTicketUnblocked, list[0].Moment)

	assert.Equal(t, http.StatusForbidden, do(t, routes, http.MethodDelete, base+"/"+created.ID, "", "writer").Code)
	assert.Equal(t, http.StatusNoContent, do(t, routes, http.MethodDelete, base+"/"+created.ID, "", "editor").Code)
	assert.Equal(t, http.StatusNotFound, do(t, routes, http.MethodPatch, base+"/"+created.ID, `{"moment":"ticket.created"}`, "editor").Code)
	assert.Equal(t, http.StatusBadRequest, do(t, routes, http.MethodPost, base, `{`, "editor").Code)
	assert.Equal(t, http.StatusBadRequest, do(t, routes, http.MethodPatch, base+"/x", `{`, "editor").Code)
	assert.Equal(t, http.StatusForbidden, do(t, routes, http.MethodGet, base, "", "player").Code)
}

func TestHandler_AutoPlayRunsAsAPersonAndRunAsMePicksTheCaller(t *testing.T) {
	s, repo, ps := personFixture(t)
	routes := NewHandler(s).Routes()
	base := "/api/workspaces/" + workspaceID + "/plays/" + ps[TypeStack].ID + "/auto-plays"
	read := func(rec *httptest.ResponseRecorder) AutoPlay {
		t.Helper()
		require.Less(t, rec.Code, 300, rec.Body.String())
		var a AutoPlay
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &a))
		return a
	}

	rec := do(t, routes, http.MethodPost, base, `{"moment":"stack.service_crashed"}`, "editor")
	created := read(rec)
	assert.Equal(t, []any{RunOnPerson, "editor"}, []any{created.RunOn, created.RunAs}, "a new one runs as its creator")
	assert.Contains(t, rec.Body.String(), `"computer_ids":[]`, "the retired list stays empty, never null")
	path := base + "/" + created.ID
	repo.autoPlays[0].RunAs = "someone-else"

	older := read(do(t, routes, http.MethodPost, base, `{"moment":"stack.service_crashed","run_on":"computer"}`, "editor"))
	assert.Equal(t, RunOnPerson, older.RunOn, "run_on computer reads as person")

	kept := read(do(t, routes, http.MethodPatch, path, `{"enabled":true,"moment":"stack.service_recovered"}`, "editor"))
	assert.Equal(t, "someone-else", kept.RunAs, "no run_as_me keeps the person")

	mine := read(do(t, routes, http.MethodPatch, path, `{"enabled":true,"moment":"stack.service_recovered","run_as_me":true}`, "editor"))
	assert.Equal(t, "editor", mine.RunAs, "run_as_me makes the caller the person")

	ticketBase := "/api/workspaces/" + workspaceID + "/plays/" + ps[TypeTicket].ID + "/auto-plays"
	ticket := read(do(t, routes, http.MethodPost, ticketBase, `{"moment":"ticket.created"}`, "editor"))
	tpath := ticketBase + "/" + ticket.ID
	assert.Equal(t, http.StatusBadRequest, do(t, routes, http.MethodPatch, tpath, `{"enabled":true,"moment":"ticket.created","run_on":"person"}`, "editor").Code,
		"switching on needs a person picked")
	assert.Equal(t, http.StatusOK, do(t, routes, http.MethodPatch, tpath, `{"enabled":true,"moment":"ticket.created","run_on":"person","run_as_me":true}`, "editor").Code)
}

func TestHandler_List_CarriesTheAutoPlaysTheirCountAndWhetherTheCallerMayEdit(t *testing.T) {
	s, _, ps := autoPlayFixture(t)
	routes := NewHandler(s).Routes()
	path := "/api/workspaces/" + workspaceID + "/plays"
	ticket := ps[TypeTicket].ID
	for _, enabled := range []bool{true, true, false} {
		a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ticket, AutoPlayInput{Moment: MomentTicketCreated})
		require.NoError(t, err)
		_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ticket, a.ID, enabled, AutoPlayInput{Moment: MomentTicketCreated})
		require.NoError(t, err)
	}

	type row struct {
		On       *int
		Listed   *int
		CanWrite bool
	}
	tests := []struct {
		name string
		user string
		want map[string]row
	}{
		{"a reader of auto plays gets them listed and the enabled ones counted, none for a play with none", "editor",
			map[string]row{ticket: {ptr(2), ptr(3), false}, ps[TypeDoc].ID: {ptr(0), ptr(0), false}}},
		{"a caller without autoplays:read gets neither field, and plays:write says they may edit", "player",
			map[string]row{ticket: {CanWrite: true}, ps[TypeDoc].ID: {CanWrite: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, routes, http.MethodGet, path, "", tt.user)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var rows []struct {
				ID          string             `json:"id"`
				AutoPlaysOn *int               `json:"auto_plays_on"`
				AutoPlays   *[]json.RawMessage `json:"auto_plays"`
				CanWrite    bool               `json:"can_write"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rows))
			got := map[string]row{}
			for _, r := range rows {
				var listed *int
				if r.AutoPlays != nil {
					listed = ptr(len(*r.AutoPlays))
				}
				got[r.ID] = row{r.AutoPlaysOn, listed, r.CanWrite}
			}
			for id, want := range tt.want {
				assert.Equal(t, want, got[id], id)
			}
		})
	}

	raw := do(t, routes, http.MethodGet, path, "", "player").Body.String()
	assert.NotContains(t, raw, "auto_plays", "the keys are left out, not null")
}

func ptr(n int) *int { return &n }

func TestHandler_AutoPlayComputerRule_IsReturnedAndKeptWhenAnEditOmitsIt(t *testing.T) {
	s, _, ps := autoPlayFixture(t)
	routes := NewHandler(s).Routes()
	base := "/api/workspaces/" + workspaceID + "/plays/" + ps[TypeTicket].ID + "/auto-plays"

	rec := do(t, routes, http.MethodPost, base, `{"moment":"ticket.created","computer_rule":{"labels_in":["gpu"]}}`, "editor")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created AutoPlay
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	assert.Equal(t, []string{"gpu"}, created.ComputerRule.LabelsIn)

	rec = do(t, routes, http.MethodPatch, base+"/"+created.ID, `{"enabled":true,"moment":"ticket.created"}`, "editor")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var kept AutoPlay
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &kept))
	assert.Equal(t, []string{"gpu"}, kept.ComputerRule.LabelsIn, "an editor that sends no rule leaves it alone")

	rec = do(t, routes, http.MethodPatch, base+"/"+created.ID, `{"moment":"ticket.created","computer_rule":{"ids":["c-1"]}}`, "editor")
	assert.Equal(t, http.StatusBadRequest, rec.Code, "ids need run_on person")
}
