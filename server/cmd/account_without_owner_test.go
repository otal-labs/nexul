package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// Disabling or removing an account says which live workspaces it leaves without an active Owner: by name to whoever may
// know of them, else as a count.
func TestAccount_LeavingWorkspacesWithoutAnOwner_SaysWhich(t *testing.T) {
	t.Parallel()
	c, db := newPrivacyCast(t)
	ctx, now := t.Context(), time.Now()
	exec := func(query string, args ...any) {
		_, err := db.Exec(query, args...)
		require.NoError(t, err)
	}
	join := func(user, workspace, role string) {
		require.NoError(t, c.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: workspace, RoleID: role, CreatedAt: now}))
	}
	_, _, err := c.store.Users.UpsertUser(ctx, &auth.Identity{UserID: "u-dave", Provider: auth.ProviderGitHub, ProviderUserID: "u-dave", Login: "dave"})
	require.NoError(t, err)
	require.NoError(t, c.store.Roles.Create(ctx, &roles.Role{ID: "role-desk", WorkspaceID: "workspace-default", Name: "Desk", Permissions: grant("accounts:write"), CreatedAt: now, UpdatedAt: now}))
	join("u-dave", "workspace-default", "role-desk")
	for i, name := range []string{"Acme", "Globex", "Initech", "Hooli", "Umbrella"} {
		require.NoError(t, c.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: name, Name: name, Slug: name, CreatedAt: now.Add(time.Duration(i) * time.Second), UpdatedAt: now}))
		require.NoError(t, c.store.Roles.Create(ctx, &roles.Role{ID: "owner-" + name, WorkspaceID: name, Name: "Owner", IsOwnerRole: true, CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, c.store.Roles.Create(ctx, &roles.Role{ID: "reader-" + name, WorkspaceID: name, Name: "Reader", CreatedAt: now, UpdatedAt: now}))
		join("u-alice", name, "owner-"+name)
	}
	join("u-dave", "Acme", "reader-Acme")
	join("u-carol", "Initech", "owner-Initech")
	join("u-dave", "Umbrella", "owner-Umbrella")
	exec(`UPDATE workspaces SET archived_at = 1 WHERE id = 'Hooli'`)

	dave, _, err := c.svc.authSvc.MintPAT(ctx, "u-dave", "test")
	require.NoError(t, err)
	ask := func(token string) string {
		rec := callAPI(t, c.h, http.MethodGet, "/api/team/u-alice/without-owner", token, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	const both = `{"workspaces":[{"id":"Acme","name":"Acme"},{"id":"Globex","name":"Globex"}],"others":0}`
	assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodGet, "/api/team/u-dave/without-owner", c.alice, "").Code, "someone who may do neither learns nothing")
	assert.JSONEq(t, both, ask(c.owner), "not the one with another active Owner, nor the archived one")
	assert.JSONEq(t, `{"workspaces":[{"id":"Acme","name":"Acme"}],"others":1}`, ask(dave), "a workspace they are not in is only counted")

	require.NoError(t, c.svc.accessSvc.SetRules(as("u-bob"), "u-bob", "instance_area", []string{"sign_ins"}, access.Targets{UserIDs: []string{"u-carol"}}, []permissions.Action{permissions.SignInsMove}, access.StateAllow))
	exec(`UPDATE roles SET permissions = '[]' WHERE id = 'role-everything'`)
	assert.JSONEq(t, `{"workspaces":[],"others":2}`, ask(c.everyBits), "someone who may only move sign-ins may ask, since that disables an account too")

	exec(`UPDATE users SET account_status = 'disabled' WHERE id = 'u-carol'`)
	assert.Contains(t, ask(c.owner), "Initech", "its other Owner can no longer sign in")
	exec(`UPDATE users SET account_status = 'active' WHERE id = 'u-carol'`)

	call := func(token, tool, args string) string {
		return strings.ReplaceAll(callToolResult(t, c.h, token, tool, args), `\"`, `"`)
	}
	answer := call(dave, "account_update", `{"id":"u-alice","status":"disabled"}`)
	assert.Contains(t, answer, `"without_owner":{"workspaces":[{"id":"Acme","name":"Acme"}],"others":1}`)
	assert.NotContains(t, answer, "Globex")
	assert.JSONEq(t, `{"workspaces":[],"others":0}`, ask(c.owner), "they already have none")
	assert.NotContains(t, call(c.owner, "account_update", `{"id":"u-alice","status":"active"}`), "without_owner")

	assert.Contains(t, call(c.owner, "account_delete", `{"id":"u-alice"}`), `"without_owner":`+both)
	exec(`DELETE FROM workspace_members WHERE workspace_id = 'Acme'`)
}
