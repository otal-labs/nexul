package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/backups"
	backupstest "github.com/otal-labs/nexul/internal/backups/testutil"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// signedInAdmin is carol, whose role holds instance:read and instance:write but not instance:restore.
func signedInAdmin(t *testing.T, store *storage.Store, svc *coreServices) string {
	t.Helper()
	ctx := t.Context()
	_, _, err := store.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-carol", Provider: auth.ProviderGitHub, ProviderUserID: "carol", Login: "carol"})
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, store.Roles.Create(ctx, &roles.Role{ID: "role-admin", WorkspaceID: "workspace-default", Name: "Admin", Permissions: permissions.SetOf(permissions.InstanceRead, permissions.InstanceWrite), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: "u-carol", WorkspaceID: "workspace-default", RoleID: "role-admin", CreatedAt: now}))
	raw, _, err := svc.authSvc.MintPAT(ctx, "u-carol", "admin")
	require.NoError(t, err)
	return raw
}

// The backup routes through the real router: a fresh instance has backups off, a bad setting is refused on its
// reason, Backup now runs against the bucket and is audited, and a restore needs both the typed name and
// instance:restore, which a role that may change the settings does not hold.
func TestBackupRoutes_ThroughTheRouter(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	ownerID, owner := signedInOwner(t, store, svc)
	admin := signedInAdmin(t, store, svc)
	// Where backups go is changed only in a person's own session (ADR 0309); the tokens still read and start them.
	ownerSession, err := svc.authSvc.CreateSession(t.Context(), ownerID)
	require.NoError(t, err)
	adminSession, err := svc.authSvc.CreateSession(t.Context(), "u-carol")
	require.NoError(t, err)
	reader := signedInReader(t, store, svc)
	bucket := backupstest.NewFakeS3("acme-backups")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		bucket.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	rec := callAPI(t, h, http.MethodGet, "/api/instance/backups/settings", owner, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"enabled":false,"endpoint":"","region":"","bucket":"","prefix":"","access_key_id":"","secret_access_key_set":false,"keep":7}`, rec.Body.String())
	rec = callAPI(t, h, http.MethodGet, "/api/instance/backups", reader, "")
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())

	// The checks call the address in the body with a signature made from the saved key, so a token may not aim them.
	verify, form := "/api/instance/backups/settings/verify?check=write", `{"endpoint":"`+srv.URL+`","bucket":"acme-backups","access_key_id":"AKIAEXAMPLE","secret_access_key":"s3cret"}`
	for _, token := range []string{owner, admin} {
		rec = callAPI(t, h, http.MethodPost, verify, token, form)
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "check a bucket in the web app")
	}
	assert.Zero(t, calls.Load(), "the address was not called")
	rec = callAPI(t, h, http.MethodPost, verify, adminSession, form)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	rec = callAPI(t, h, http.MethodPost, "/api/instance/backups", owner, "")
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "save the bucket and its keys")
	rec = callAPI(t, h, http.MethodPut, "/api/instance/backups/settings", ownerSession, `{"endpoint":"`+srv.URL+`","bucket":"no-such-bucket","access_key_id":"AKIAEXAMPLE","secret_access_key":"s3cret"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "could not be reached")

	rec = callAPI(t, h, http.MethodPut, "/api/instance/backups/settings", adminSession, `{"endpoint":"`+srv.URL+`","bucket":"acme-backups","access_key_id":"AKIAEXAMPLE","secret_access_key":"s3cret"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "s3cret", "the secret key never comes back")
	assert.Contains(t, rec.Body.String(), `"secret_access_key_set":true`)

	rec = callAPI(t, h, http.MethodPost, "/api/instance/backups", admin, "")
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	svc.backupsSvc.Wait()
	rec = callAPI(t, h, http.MethodGet, "/api/instance/backups?limit=10", admin, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var page struct {
		Items   []backups.Backup `json:"items"`
		Total   int              `json:"total"`
		HasMore bool             `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	assert.Equal(t, 1, page.Total)
	assert.False(t, page.HasMore)
	made := page.Items[0]
	require.Equal(t, backups.StatusCompleted, made.Status, made.Error)
	assert.Equal(t, "u-carol", made.StartedBy)

	restore := "/api/instance/backups/" + made.ID + "/restore"
	rec = callAPI(t, h, http.MethodPost, restore, admin, `{"confirm":"`+made.Name+`"}`)
	require.Equal(t, http.StatusForbidden, rec.Code, "changing the settings does not give the restore: "+rec.Body.String())
	rec = callAPI(t, h, http.MethodPost, restore, owner, `{"confirm":"restore"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "confirm must repeat the backup's name")
	rec = callAPI(t, h, http.MethodPost, "/api/instance/backups/no-such-backup/restore", owner, `{"confirm":"x"}`)
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	var audited []string
	for _, row := range auditRows(t, store) {
		audited = append(audited, row.Action)
	}
	assert.Contains(t, audited, "POST /api/instance/backups")
	assert.Contains(t, audited, "POST "+restore, "a refused restore is still a recorded attempt")
}

// A change proposed over MCP through the real router: a plain key is refused and kept nowhere, the proposal changes
// nothing, no token or view-as decides it, and the Owner's own session does.
func TestBackupProposal_ThroughTheRouter(t *testing.T) {
	t.Parallel()
	const key = "wJalrXUtnFEMIexampleplainkey"
	db := migrated.DB(t)
	h, store, svc := routerOver(t, db)
	ownerID, owner := signedInOwner(t, store, svc)
	reader := signedInReader(t, store, svc)
	session, err := svc.authSvc.CreateSession(t.Context(), ownerID)
	require.NoError(t, err)
	asking, gated, err := svc.authSvc.MintPAT(t.Context(), ownerID, "ask first")
	require.NoError(t, err)
	require.NoError(t, svc.authSvc.SetAskTools(identitytest.OwnDevice(signedIn(ownerID)), ownerID, gated.ID, []string{"instance_update"}))

	for _, token := range []string{owner, session, asking} {
		text, failed := toolText(t, h, token, "instance_update", `{"backups":{"bucket":"acme-backups","secret_access_key":"`+key+`"}}`)
		require.True(t, failed, text)
		assert.NotContains(t, text, key)
	}
	_, failed := toolText(t, h, reader, "instance_update", `{"backups":{"keep":3}}`)
	require.True(t, failed, "whoever may not change the settings proposes nothing")
	file := filepath.Join(t.TempDir(), "copy.db")
	_, err = db.ExecContext(t.Context(), "VACUUM INTO ?", file)
	require.NoError(t, err)
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), key, "no audit row, event, approval or proposal holds the key")

	text, failed := toolText(t, h, owner, "instance_update", `{"backups":{"keep":3}}`)
	require.False(t, failed, text)
	text, failed = toolText(t, h, owner, "instance_get", `{}`)
	require.False(t, failed, text)
	assert.Contains(t, text, `"token_name":"audit test"`, "instance_get says a proposal waits")

	rec := callAPI(t, h, http.MethodGet, "/api/instance/backups/settings", session, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var view backups.View
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &view))
	require.NotNil(t, view.Proposal)
	assert.Equal(t, backups.DefaultKeep, view.Keep)

	path := "/api/instance/backups/proposals/" + view.Proposal.ID
	body := `{"settings_revision":"` + view.Proposal.SettingsRevision + `"}`
	for token, refused := range map[string]int{owner: http.StatusForbidden, reader: http.StatusForbidden, asking: http.StatusUnauthorized} {
		assert.Equal(t, refused, callAPI(t, h, http.MethodPost, path+"/approve", token, body).Code)
		assert.Equal(t, refused, callAPI(t, h, http.MethodDelete, path, token, "").Code)
	}
	assert.Equal(t, http.StatusConflict, callAPI(t, h, http.MethodPost, path+"/approve", session, `{}`).Code, "a page that names no settings approves nothing")
	rec = callAPI(t, h, http.MethodPost, path+"/approve", session, body)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"keep":3`)
	assert.NotContains(t, rec.Body.String(), `"proposal"`)
}

// A proposal goes no further than its proposer's own access: revoking the token or taking the permission away refuses
// the approval and says why on the card, while the end of a run, which revokes the run's token, does not.
func TestBackupProposal_OutlivesNeitherItsTokenNorItsPersonsPermission(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	ownerID, _ := signedInOwner(t, store, svc)
	signedInAdmin(t, store, svc)
	session, err := svc.authSvc.CreateSession(t.Context(), ownerID)
	require.NoError(t, err)
	waiting := func(token string) *backups.ProposalView {
		t.Helper()
		if token != "" {
			// carol's answer is an error whose settings her role may not read, though the proposal is kept.
			_, _ = toolText(t, h, token, "instance_update", `{"backups":{"keep":3}}`)
		}
		var view backups.View
		require.NoError(t, json.Unmarshal(callAPI(t, h, http.MethodGet, "/api/instance/backups/settings", session, "").Body.Bytes(), &view))
		require.NotNil(t, view.Proposal)
		return view.Proposal
	}
	approve := func(p *backups.ProposalView) *httptest.ResponseRecorder {
		return callAPI(t, h, http.MethodPost, "/api/instance/backups/proposals/"+p.ID+"/approve", session, `{"settings_revision":"`+p.SettingsRevision+`"}`)
	}
	adminCtx := signedIn("u-carol")

	// Read with a token of the proposer's own that may only read, the card still says what the person may do.
	reading := identity.WithActor(t.Context(), identity.Actor{ID: ownerID, Scopes: []string{string(permissions.InstanceRead)}})
	may, err := svc.accessSvc.PersonHolds(reading, ownerID, permissions.InstanceWrite)
	require.NoError(t, err)
	assert.True(t, may)
	may, err = svc.accessSvc.HoldsAnywhere(reading, ownerID, permissions.InstanceWrite)
	require.NoError(t, err)
	assert.False(t, may)

	raw, pat, err := svc.authSvc.MintPAT(adminCtx, "u-carol", "laptop")
	require.NoError(t, err)
	p := waiting(raw)
	assert.Empty(t, p.Blocked)
	require.NoError(t, svc.authSvc.RevokePAT(adminCtx, "u-carol", pat.ID))
	assert.Contains(t, waiting("").Blocked, "was revoked")
	rec := approve(p)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "was revoked")

	raw, _, err = svc.authSvc.MintPAT(adminCtx, "u-carol", "desktop")
	require.NoError(t, err)
	p = waiting(raw)
	require.NoError(t, store.WorkspaceMembers.RemoveMember(t.Context(), "workspace-default", "u-carol"))
	assert.Contains(t, waiting("").Blocked, "may no longer change")
	rec = approve(p)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	rec = callAPI(t, h, http.MethodDelete, "/api/instance/backups/proposals/"+p.ID, session, "")
	require.Equal(t, http.StatusOK, rec.Code, "it can still be dismissed: "+rec.Body.String())

	raw, _, err = svc.authSvc.MintRunPAT(signedIn(ownerID), ownerID, "run", "computer-1", time.Now().Add(time.Hour), mcptool.ToolsetFull)
	require.NoError(t, err)
	p = waiting(raw)
	_, err = svc.authSvc.RevokeRunPATs(t.Context(), runGoesOn(store))
	require.NoError(t, err)
	rec = approve(p)
	require.Equal(t, http.StatusOK, rec.Code, "the run ended, nobody took its access away: "+rec.Body.String())

	for _, tt := range []struct {
		user, token string
		gone        bool
	}{{ownerID, "", false}, {ownerID, "no-such-token", true}, {"no-such-account", "", true}} {
		gone, err := svc.authSvc.ProposerGone(t.Context(), tt.user, tt.token)
		require.NoError(t, err)
		assert.Equal(t, tt.gone, gone, tt)
	}
}
