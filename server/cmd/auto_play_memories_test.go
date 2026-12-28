package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
)

// An auto play takes only memories its editor can read, and says of a hidden one what it says of one that is not there;
// one that somebody who can read it picked stays through the editor's other changes.
func TestAutoPlays_TakeOnlyMemoriesTheEditorCanRead(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc
	now := time.Now()
	require.NoError(t, f.store.Roles.Create(t.Context(), &roles.Role{ID: "role-auto", WorkspaceID: wsDefault, Name: "Auto", CreatedAt: now, UpdatedAt: now,
		Permissions: grant("plays:read", "autoplays:read", "autoplays:write", "memories:read")}))
	_, err := f.db.Exec(`UPDATE member_roles SET role_id = 'role-auto' WHERE user_id = ?`, uEditor)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-closed', 'Closed', 'CLO', 1, ?, 1, 1)`, wsDefault)
	require.NoError(t, err)
	listRolesIn(t, f.db, pGeneral)
	open, err := s.memoriesSvc.Create(as(uOwner), pGeneral, "Style", "always", "Tabs", false, "")
	require.NoError(t, err)
	hidden, err := s.memoriesSvc.Create(as(uOwner), "p-closed", "Payroll", "never", "Secret", false, "")
	require.NoError(t, err)
	play, err := s.playsSvc.Create(as(uOwner), wsDefault, plays.CreateInput{Label: "Triage", Type: plays.TypeTicket, ShowWhenStage: new(plays.StageBacklog)})
	require.NoError(t, err)
	with := func(ids ...string) plays.AutoPlayInput {
		return plays.AutoPlayInput{Moment: plays.MomentTicketCreated, RunOn: plays.RunOnDeveloper, MemoryIDs: ids}
	}

	for _, id := range []string{hidden.ID, "m-nowhere"} {
		_, err = s.playsSvc.CreateAutoPlay(as(uEditor), wsDefault, play.ID, with(open.ID, id))
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.EqualError(t, err, "invalid: no memory you can read in this workspace has this id: "+id+"; memory_list shows the ids")
	}
	_, err = s.playsSvc.CreateAutoPlay(as(uEditor), wsDefault, play.ID, with(open.ID))
	require.NoError(t, err)

	a, err := s.playsSvc.CreateAutoPlay(as(uOwner), wsDefault, play.ID, with(hidden.ID))
	require.NoError(t, err)
	a, err = s.playsSvc.UpdateAutoPlay(as(uEditor), wsDefault, play.ID, a.ID, true, with(hidden.ID, open.ID))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{hidden.ID, open.ID}, a.MemoryIDs)
	rec := serveAs(plays.NewHandler(s.playsSvc).Routes(), uEditor, http.MethodPatch, "/api/workspaces/"+wsDefault+"/plays/"+play.ID+"/auto-plays/"+a.ID,
		`{"enabled":true,"moment":"ticket.created","run_on":"developer","memory_ids":["`+hidden.ID+`","m-nowhere"]}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "m-nowhere")
	assert.NotContains(t, rec.Body.String(), hidden.ID)
}
