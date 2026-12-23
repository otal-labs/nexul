package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/mcp/outbound/outboundtest"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/toolservers"
)

// signIn signs the rig's Owner in to server id at srv, and returns the server as the page then shows it.
func (g *outsideRig) signIn(t *testing.T, srv *outboundtest.Server, id string) toolservers.View {
	t.Helper()
	var v toolservers.View
	require.NoError(t, json.Unmarshal([]byte(g.api(t, http.MethodPost, "/api/mcp-servers/sign-in", `{"code":"good","state":"`+g.startSignIn(t, srv, id)+`"}`, http.StatusOK)), &v))
	return v
}

func (g *outsideRig) startSignIn(t *testing.T, srv *outboundtest.Server, id string) (state string) {
	t.Helper()
	var page struct{ URL string }
	require.NoError(t, json.Unmarshal([]byte(g.api(t, http.MethodPost, "/api/mcp-servers/"+id+"/sign-in", `{}`, http.StatusOK)), &page))
	return srv.Approve(t, page.URL)
}

func TestOutsideServers_ASignInIsRefreshedAndEndsWithItsServer(t *testing.T) {
	t.Parallel()
	g := newOutsideRig(t)
	srv := outboundtest.New(t)
	_, err := g.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	var v toolservers.View
	require.NoError(t, json.Unmarshal([]byte(g.api(t, http.MethodPost, "/api/workspaces/workspace-default/mcp-servers", `{"name":"linear","url":"`+srv.URL+`","sign_in":true}`, http.StatusCreated)), &v))
	assert.Equal(t, "needs a person to sign in", v.Problem)
	g.api(t, http.MethodPut, "/api/workspaces/workspace-default/mcp-servers/plays/"+g.play, `{"server_ids":["`+v.ID+`"]}`, http.StatusOK)
	_, err = g.svc.mcpServersSvc.ReadyFor(t.Context(), g.play)
	require.ErrorContains(t, err, "linear, which needs a person to sign in", "a play says so before it starts")

	v = g.signIn(t, srv, v.ID)
	assert.Equal(t, g.owner, v.SignedInBy)
	require.Len(t, v.Tools, 1)
	g.readTools(t, v)
	run := g.run(t, "tr-1", g.play, v.ID)
	works := func(why string) {
		t.Helper()
		text, failed := toolText(t, g.h, run, "outside_linear_find", `{}`)
		assert.False(t, failed, "%s: %s", why, text)
	}
	works("signed in")
	assert.Zero(t, srv.Refreshed())

	_, err = g.store.MCPServers.Update(t.Context(), v.ID, func(s *toolservers.Server) error {
		s.SignIn.Grant.Expires = time.Now().Add(-time.Minute)
		return nil
	})
	require.NoError(t, err)
	var calls sync.WaitGroup
	for range 4 {
		calls.Go(func() { works("its token ran out") })
	}
	calls.Wait()
	assert.Equal(t, 1, srv.Refreshed(), "four calls at once refresh it once, since a refresh token works once")

	_, err = g.store.MCPServers.Update(t.Context(), v.ID, func(s *toolservers.Server) error {
		s.SignIn.Grant.Since = time.Now().Add(-time.Hour)
		return nil
	})
	require.NoError(t, err)
	srv.Refuse()
	works("refused before its time")
	assert.Equal(t, 2, srv.Refreshed())

	before, err := g.store.MCPServers.Get(t.Context(), v.ID)
	require.NoError(t, err)
	g.signIn(t, srv, v.ID)
	assert.Equal(t, []string{before.SignIn.Grant.Refresh}, srv.Revoked(), "signing in again ends the sign-in before")

	srv.End()
	_, err = g.store.MCPServers.Update(t.Context(), v.ID, func(s *toolservers.Server) error {
		s.SignIn.Grant.Since = time.Now().Add(-time.Hour)
		return nil
	})
	require.NoError(t, err)
	text, failed := toolText(t, g.h, run, "outside_linear_find", `{}`)
	assert.True(t, failed)
	assert.Contains(t, text, "needs a person to sign in again")
	_, err = g.svc.mcpServersSvc.ReadyFor(t.Context(), g.play)
	require.ErrorContains(t, err, "needs a person to sign in")

	v = g.signIn(t, srv, v.ID)
	works("signed in again, its tools as they were left")
	held, err := g.store.MCPServers.Get(t.Context(), v.ID)
	require.NoError(t, err)
	g.api(t, http.MethodDelete, "/api/mcp-servers/"+v.ID, "", http.StatusNoContent)
	assert.Contains(t, srv.Revoked(), held.SignIn.Grant.Refresh, "removing the server ends the sign-in there too")
}

func TestOutsideServers_ASignInIsFinishedOnlyByWhoStartedIt(t *testing.T) {
	t.Parallel()
	g := newOutsideRig(t)
	srv := outboundtest.New(t)
	_, err := g.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	var v toolservers.View
	require.NoError(t, json.Unmarshal([]byte(g.api(t, http.MethodPost, "/api/workspaces/workspace-default/mcp-servers", `{"name":"linear","url":"`+srv.URL+`","sign_in":true}`, http.StatusCreated)), &v))

	_, _, err = g.store.Users.UpsertUser(t.Context(), &auth.Identity{UserID: "u-bob", Provider: auth.ProviderGitHub, ProviderUserID: "bob", Login: "bob"})
	require.NoError(t, err)
	require.NoError(t, g.store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: "u-bob", WorkspaceID: "workspace-default", RoleID: "role-owner", CreatedAt: time.Now()}))
	bob, err := g.svc.authSvc.CreateSession(t.Context(), "u-bob")
	require.NoError(t, err)
	state := g.startSignIn(t, srv, v.ID)
	back := `{"code":"good","state":"` + state + `"}`
	rec := callAPI(t, g.h, http.MethodPost, "/api/mcp-servers/sign-in", bob, back)
	assert.Equal(t, http.StatusForbidden, rec.Code, "an Owner too: %s", rec.Body.String())
	g.api(t, http.MethodPost, "/api/mcp-servers/sign-in", back, http.StatusConflict)

	// An answer from the server's page that says no saves nothing either.
	g.api(t, http.MethodPost, "/api/mcp-servers/sign-in", `{"error":"access_denied","state":"`+g.startSignIn(t, srv, v.ID)+`"}`, http.StatusConflict)
	token, _, err := g.svc.authSvc.MintPAT(t.Context(), g.owner, "agent")
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, callAPI(t, g.h, http.MethodPost, "/api/mcp-servers/"+v.ID+"/sign-in", token, `{}`).Code)

	held, err := g.store.MCPServers.Get(t.Context(), v.ID)
	require.NoError(t, err)
	assert.Nil(t, held.SignIn.Grant)
}

func TestOutsideServers_ASignInIsUsedOnlyWhileItsPersonMayUseTheWorkspace(t *testing.T) {
	t.Parallel()
	g := newOutsideRig(t)
	srv := outboundtest.New(t)
	_, err := g.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	var v toolservers.View
	require.NoError(t, json.Unmarshal([]byte(g.api(t, http.MethodPost, "/api/workspaces/workspace-default/mcp-servers",
		`{"name":"linear","url":"`+srv.URL+`","sign_in":true,"client_id":"`+outboundtest.TypedID+`","client_secret":"`+outboundtest.TypedSecret+`"}`, http.StatusCreated)), &v))
	g.api(t, http.MethodPost, "/api/mcp-servers/"+v.ID+"/check", "", http.StatusConflict)

	_, _, err = g.store.Users.UpsertUser(t.Context(), &auth.Identity{UserID: "u-bob", Provider: auth.ProviderGitHub, ProviderUserID: "bob", Login: "bob"})
	require.NoError(t, err)
	joins := func() {
		require.NoError(t, g.store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: "u-bob", WorkspaceID: "workspace-default", RoleID: "role-owner", CreatedAt: time.Now()}))
	}
	joins()
	owner := g.session
	g.session, err = g.svc.authSvc.CreateSession(t.Context(), "u-bob")
	require.NoError(t, err)
	v = g.signIn(t, srv, v.ID)
	assert.Equal(t, "u-bob", v.SignedInBy)
	g.readTools(t, v)
	g.session = owner
	g.api(t, http.MethodPut, "/api/workspaces/workspace-default/mcp-servers/plays/"+g.play, `{"server_ids":["`+v.ID+`"]}`, http.StatusOK)
	run := g.run(t, "tr-1", g.play, v.ID)
	exec := func(query string) {
		t.Helper()
		_, err := g.db.ExecContext(t.Context(), query)
		require.NoError(t, err)
	}
	works := func(why string) {
		t.Helper()
		text, failed := toolText(t, g.h, run, "outside_linear_find", `{}`)
		assert.False(t, failed, "%s: %s", why, text)
	}
	refused := func(why string) {
		t.Helper()
		const says = "acts as bob, who can no longer use this workspace"
		text, failed := toolText(t, g.h, run, "outside_linear_find", `{}`)
		assert.True(t, failed, why)
		assert.Contains(t, text, says, why)
		assert.NotContains(t, toolList(t, g.h, run), "outside_linear", why)
		_, err := g.svc.mcpServersSvc.ReadyFor(t.Context(), g.play)
		assert.ErrorContains(t, err, says, why)
		assert.Contains(t, g.api(t, http.MethodGet, "/api/workspaces/workspace-default/mcp-servers", "", http.StatusOK), `"signed_in_gone":true`, why)
	}
	works("bob is here")
	exec(`UPDATE member_roles SET role_id = 'role-owner' WHERE user_id = 'u-bob'`)
	exec(`UPDATE users SET account_status = 'disabled' WHERE id = 'u-bob'`)
	refused("bob's account is disabled")
	exec(`UPDATE users SET account_status = 'active' WHERE id = 'u-bob'`)
	works("enabled again, with no new sign-in")
	exec(`DELETE FROM workspace_members WHERE user_id = 'u-bob'`)
	refused("bob left")
	joins()
	works("bob came back")
	exec(`DELETE FROM member_roles WHERE user_id = 'u-bob'`)
	works("bob lost his permissions, not the workspace")
	exec(`DELETE FROM workspace_members WHERE user_id = 'u-bob'`)

	v = g.signIn(t, srv, v.ID)
	assert.Equal(t, g.owner, v.SignedInBy)
	works("somebody else signed in")
	assert.Empty(t, srv.Revoked(), "the same typed app: ending the old sign-in may end the new one")
}
