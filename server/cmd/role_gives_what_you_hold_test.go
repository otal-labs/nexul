package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// roleGiving is a workspace where HR runs its people and reads the general project. Three roles hold nothing by
// themselves: Ops's rules allow a machine, Inside's allow one of each thing in the workspace, none of which HR may open,
// and Quiet's deny a doc.
type roleGiving struct {
	permFixture
	hr string
}

const (
	roleOps    = "role-ops"
	roleInside = "role-inside"
	roleQuiet  = "role-quiet"
)

func newRoleGiving(t *testing.T) roleGiving {
	t.Helper()
	return seedRoleGiving(t, newPermFixture(t))
}

func seedRoleGiving(t *testing.T, f permFixture) roleGiving {
	t.Helper()
	ctx, now, hr := t.Context(), time.Now(), "u-hr"
	for _, id := range []string{hr, "u-new", "later"} {
		_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: id})
		require.NoError(t, err)
	}
	require.NoError(t, f.store.Allowlist.Add(ctx, "later"))
	for _, r := range []*roles.Role{
		{ID: "role-hr", Name: "HR", Permissions: grant("members:read", "members:write", "roles:write", "roles:delete", "docs:read", "tickets:read")},
		{ID: roleOps, Name: "Ops"},
		{ID: roleInside, Name: "Inside"},
		{ID: roleQuiet, Name: "Quiet"},
	} {
		r.WorkspaceID, r.CreatedAt, r.UpdatedAt = wsDefault, now, now
		require.NoError(t, f.store.Roles.Create(ctx, r))
	}
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: hr, WorkspaceID: wsDefault, RoleID: "role-hr", CreatedAt: now}))
	_, err := f.db.Exec(`INSERT INTO machines (id, name, stack_root, reported_hostname, first_seen, last_seen) VALUES ('m-1', 'edge', '/data/nexul', 'edge', 1, 1)`)
	require.NoError(t, err)
	for _, q := range []string{
		`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-far', 'Far', 'FAR', 9, 'workspace-default', 1, 1)`,
		`INSERT INTO doc_folders (id, project_id, name, created_at, updated_at) VALUES ('f-far', 'p-far', 'Plans', 1, 1)`,
		`INSERT INTO docs (id, project_id, folder_id, title, body, version, created_at, updated_at) VALUES ('d-far', 'p-far', 'f-far', 'Plan', '{"type":"doc","content":[]}', 1, 1, 1)`,
		`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-far', 'p-far', 'far', 'far', 'edge', 'compose', 1, 1)`,
		`INSERT INTO plays (id, workspace_id, label, type, created_at, updated_at) VALUES ('play-far', 'workspace-default', 'Nightly', 'ticket', 1, 1)`,
		`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('ch-far', 'workspace-default', 'channel', 'far', 'u-owner', 1, 1)`,
	} {
		_, err := f.db.Exec(q)
		require.NoError(t, err)
	}
	rf := roleGiving{permFixture: f, hr: hr}
	for kind, r := range map[string]struct {
		id      string
		actions []permissions.Action
	}{
		"project": {"p-far", []permissions.Action{permissions.ProjectsOpen, permissions.TicketsWrite, permissions.StacksWrite}},
		"folder":  {"f-far", []permissions.Action{permissions.DocsWrite}},
		"doc":     {"d-far", []permissions.Action{permissions.DocsRead, permissions.DocsDelete}},
		"stack":   {"s-far", []permissions.Action{permissions.StacksRead, permissions.StacksWrite, permissions.DeploysWrite}},
		"play":    {"play-far", []permissions.Action{permissions.PlaysRead, permissions.PlaysRun}},
		"channel": {"ch-far", []permissions.Action{permissions.ChannelsPost}},
	} {
		rf.rule(t, kind, r.id, access.Targets{RoleIDs: []string{roleInside}}, access.StateAllow, r.actions...)
	}
	rf.rule(t, "project", pGeneral, access.Targets{RoleIDs: []string{"role-hr"}}, access.StateAllow, permissions.ProjectsOpen)
	rf.rule(t, "machine", "m-1", access.Targets{RoleIDs: []string{roleOps}}, access.StateAllow, permissions.MachinesSee, permissions.MachinesShell)
	rf.rule(t, "doc", f.doc, access.Targets{RoleIDs: []string{roleQuiet}}, access.StateDeny, permissions.DocsRead)
	return rf
}

func (f roleGiving) rule(t *testing.T, kind, id string, to access.Targets, state string, actions ...permissions.Action) {
	t.Helper()
	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, kind, []string{id}, to, actions, state))
}

// doors is every way a person gives someone a role, as actor.
func (f roleGiving) doors(actor, roleID string) map[string]func() error {
	ctx, s := as(actor), f.svc.tenancySvc
	return map[string]func() error{
		"to themselves":          func() error { return s.UpdateMemberRoles(ctx, actor, wsDefault, actor, []string{roleID}, nil) },
		"to a member":            func() error { return s.UpdateMemberRoles(ctx, actor, wsDefault, uPlain, []string{roleID}, nil) },
		"to an account":          func() error { return s.AddMember(ctx, actor, wsDefault, "u-new", roleID) },
		"to an account by login": func() error { return s.InviteMember(ctx, actor, wsDefault, "later", roleID) },
		"through a link": func() error {
			_, err := f.svc.invitationSvc.Create(ctx, actor, tenancy.CreateInvitationInput{Grants: []*tenancy.InvitationGrant{{WorkspaceID: wsDefault, RoleID: roleID}}})
			return err
		},
		"as what a first single sign-on gives": func() error { return mayGiveJoinRole(f.svc.tenancySvc)(ctx, roleID) },
	}
}

// Whoever manages members gives a role whatever its rules open inside the workspace, and one whose rules reach onto a
// machine only when they hold that there (ADR 0148), whichever way they give it.
func TestRoles_AreHeldToWhatTheirRulesOpenBeyondTheWorkspace_AtEveryDoor(t *testing.T) {
	t.Parallel()
	for name := range newRoleGiving(t).doors("", "") {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRoleGiving(t)
			_, err := f.store.Settings.Set(t.Context(), "https://nexul.example.com")
			require.NoError(t, err)

			err = f.doors(f.hr, roleOps)[name]()
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			assert.Contains(t, err.Error(), "machines:see on a machine", "it says what is missing")
			assert.NotContains(t, err.Error(), "edge", "and never names what they can't see")
			require.NoError(t, f.doors(f.hr, roleInside)[name](), "nothing in the workspace is asked of them")

			for _, giver := range []string{f.hr, uOwner} {
				f = newRoleGiving(t)
				_, err = f.store.Settings.Set(t.Context(), "https://nexul.example.com")
				require.NoError(t, err)
				f.rule(t, "machine", "m-1", access.Targets{UserIDs: []string{f.hr}}, access.StateAllow, permissions.MachinesSee, permissions.MachinesShell)
				require.NoError(t, f.doors(giver, roleOps)[name](), "someone who holds it there may, and the Owner always")
			}
		})
	}
}

// Publishing on the public web reaches beyond the workspace as a machine does (ADR 0148): a role whose rule allows it, on a
// project or on a folder or doc in one, is given only by someone who holds it there, whichever way they give it.
func TestRoles_WhoseRulesPublish_AreGivenOnlyByWhoeverPublishesThere(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	_, err := f.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	inside, hr := access.Targets{RoleIDs: []string{roleInside}}, access.Targets{UserIDs: []string{f.hr}}
	for _, r := range []struct {
		kind, id string
		action   permissions.Action
	}{
		{"project", "p-far", permissions.DocsPublish},
		{"project", "p-far", permissions.StacksPublish},
		{"project", "p-far", permissions.TicketsPublish},
		{"folder", "f-far", permissions.DocsPublish},
		{"doc", "d-far", permissions.DocsPublish},
	} {
		f.rule(t, r.kind, r.id, inside, access.StateAllow, r.action)
		for name, give := range f.doors(f.hr, roleInside) {
			err := give()
			require.ErrorIs(t, err, apperrs.ErrForbidden, "%s, %s on a %s", name, r.action, r.kind)
			require.ErrorContains(t, err, string(r.action)+" on a "+r.kind, name)
		}
		f.rule(t, "project", "p-far", hr, access.StateAllow, permissions.ProjectsOpen, r.action)
		require.NoError(t, f.doors(f.hr, roleInside)["through a link"](), "they hold %s there now", r.action)
		f.rule(t, "project", "p-far", hr, access.StateFallback, permissions.ProjectsOpen, r.action)
		require.NoError(t, f.doors(uOwner, roleInside)["through a link"]())
		f.rule(t, r.kind, r.id, inside, access.StateFallback, r.action)
	}
	for name, give := range f.doors(f.hr, roleInside) {
		require.NoError(t, give(), name)
	}
}

// An instance area reaches beyond the workspace as a machine does.
func TestRoles_WhoseRulesReachAnInstanceArea_AreNotGiven(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	to := access.Targets{RoleIDs: []string{roleInside}}
	f.rule(t, "instance_area", "accounts", to, access.StateAllow, permissions.AccountsRead)
	err := f.doors(f.hr, roleInside)["to a member"]()
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	require.ErrorContains(t, err, "accounts:read on an instance area")
	f.rule(t, "instance_area", "accounts", to, access.StateFallback, permissions.AccountsRead)
	require.NoError(t, f.doors(f.hr, roleInside)["to a member"]())
}

// The Owner of a second workspace holds no instance permission by it, and still deletes any role of theirs somebody holds;
// an administrator there, held to what they hold, does not.
func TestRoles_AWorkspacesOwnerDeletesAHeldRoleCarryingInstancePermissions(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	ctx, now := t.Context(), time.Now()
	require.NoError(t, f.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: "ws-beta", Name: "Beta", Slug: "beta", CreatedAt: now, UpdatedAt: now}))
	for _, r := range []*roles.Role{
		{ID: "beta-owner", Name: "Owner", IsOwnerRole: true},
		{ID: "beta-roles", Name: "Roles", Permissions: grant("roles:write", "roles:delete")},
		{ID: "beta-devops", Name: "DevOps", Permissions: grant("machines:deploy")},
	} {
		r.WorkspaceID, r.CreatedAt, r.UpdatedAt = "ws-beta", now, now
		require.NoError(t, f.store.Roles.Create(ctx, r))
	}
	for user, role := range map[string]string{uManager: "beta-owner", f.hr: "beta-roles", uPlain: "beta-devops"} {
		require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: "ws-beta", RoleID: role, CreatedAt: now}))
	}
	f.rule(t, "machine", "m-1", access.Targets{RoleIDs: []string{"beta-devops"}}, access.StateDeny, permissions.MachinesShell)

	require.ErrorIs(t, f.svc.rolesSvc.Delete(as(f.hr), "ws-beta", "beta-devops", f.hr), apperrs.ErrForbidden)
	require.NoError(t, f.svc.rolesSvc.Delete(as(uManager), "ws-beta", "beta-devops", uManager))
}

// Whatever credential HR's request comes in on, it gives the role that stays inside the workspace and not the one that
// reaches a machine; an approval lets the call run and holds nothing for them, and a view gives neither.
func TestRoles_AreHeldToWhatTheirRulesOpen_OnEveryCredential(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	h, store, svc := routerOver(t, db)
	svc.authSvc.SetApprovalHold(50 * time.Millisecond)
	f := seedRoleGiving(t, seedPermFixture(t, db, svc, store))
	ctx := t.Context()
	session, err := svc.authSvc.CreateSession(ctx, f.hr)
	require.NoError(t, err)
	ownerSession, err := svc.authSvc.CreateSession(ctx, uOwner)
	require.NoError(t, err)
	token, _, err := svc.authSvc.MintPAT(ctx, f.hr, "script")
	require.NoError(t, err)
	gated, pat, err := svc.authSvc.MintPAT(ctx, f.hr, "Laptop agent")
	require.NoError(t, err)
	rec := callAPI(t, h, http.MethodPatch, "/api/auth/tokens/"+pat.ID, session, `{"ask_tools":["project_create"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	c := gatedCast{h: h, db: db, store: store, svc: svc, session: session}

	const member = "/api/workspaces/workspace-default/members/" + uPlain
	api := func(bearer string) func(string) string {
		return func(roleID string) string {
			return callAPI(t, h, http.MethodPatch, member, bearer, `{"role_ids":["role-plain","`+roleID+`"]}`).Body.String()
		}
	}
	tool := func(bearer string) func(string) string {
		return func(roleID string) string {
			text, _ := c.call(t, h, bearer, "account_update", `{"id":"`+uPlain+`","workspaces":[{"workspace_id":"workspace-default","add_roles":["`+roleID+`"]}]}`)
			return text
		}
	}
	holds := func(roleID string) bool {
		m, err := store.WorkspaceMembers.Member(ctx, wsDefault, uPlain)
		require.NoError(t, err)
		return slices.Contains(m.RoleIDs, roleID)
	}
	for name, give := range map[string]func(string) string{
		"a session":         api(session),
		"a personal token":  api(token),
		"an agent":          tool(token),
		"a session's agent": tool(session),
		"an ask-first token, once approved": func(roleID string) string {
			assert.Contains(t, tool(gated)(roleID), "waits for approval")
			rec := callAPI(t, h, http.MethodPost, "/api/auth/approvals/"+c.waitingApproval(t, h)+"/approve", session, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			return tool(gated)(roleID)
		},
	} {
		assert.Contains(t, give(roleOps), "machines:see on a machine", name)
		assert.False(t, holds(roleOps), name)
		give(roleInside)
		assert.True(t, holds(roleInside), name)
		require.NoError(t, svc.tenancySvc.UpdateMemberRoles(as(uOwner), uOwner, wsDefault, uPlain, nil, []string{roleInside}))
	}

	view := viewAsFixture{h: h}
	for _, roleID := range []string{roleOps, roleInside} {
		rec := view.doWith(t, ownerSession, http.MethodPatch, member, `{"role_ids":["role-plain","`+roleID+`"]}`, asMember(f.hr)...)
		assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.False(t, holds(roleID), "a view changes nothing")
	}
}

// A link is held to what its creator holds each time it is read, so one whose role gained a rule since, or whose creator
// lost what the rule opens, admits nobody.
func TestRoles_WhoseRulesOpenMoreThanTheLinksCreatorHoldsNow_AdmitNobody(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	_, err := f.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	toHR := access.Targets{UserIDs: []string{f.hr}}
	f.rule(t, "machine", "m-1", toHR, access.StateAllow, permissions.MachinesSee, permissions.MachinesShell)
	link, err := f.svc.invitationSvc.Create(as(f.hr), f.hr, tenancy.CreateInvitationInput{Grants: []*tenancy.InvitationGrant{{WorkspaceID: wsDefault, RoleID: roleOps}}})
	require.NoError(t, err)
	open := func() error {
		_, err := f.svc.invitationSvc.Preview(t.Context(), link.URL[strings.LastIndex(link.URL, "#")+1:])
		return err
	}
	require.NoError(t, open())

	f.rule(t, "machine", "m-1", toHR, access.StateFallback, permissions.MachinesShell)
	require.ErrorIs(t, open(), apperrs.ErrNotFound)
	const why = "whoever made it no longer holds machines:shell on a machine, which a rule of its roles allows"
	list, err := f.svc.invitationSvc.List(as(uOwner), uOwner)
	require.NoError(t, err)
	require.Len(t, list.Invitations, 1)
	assert.Equal(t, why, list.Invitations[0].Stopped, "who manages the link is told what is missing, never where")
	require.ErrorContains(t, f.svc.invitationSvc.Send(as(uOwner), uOwner, link.Invitation.ID, link.URL[strings.LastIndex(link.URL, "#")+1:], "sam@example.com"), why)
}

// Taking a role away hands back what its rules deny, so it takes holding that; deleting the role takes it from everyone.
func TestRoles_WhoseRulesDenyWhatTheActorDoesNotHold_AreNotTaken(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	s := f.svc.tenancySvc
	take := func(actor, from string) error {
		return s.UpdateMemberRoles(as(actor), actor, wsDefault, from, nil, []string{roleQuiet})
	}
	reads := func() bool {
		can, err := f.svc.accessSvc.Can(as(f.hr), f.hr, f.doc, permissions.DocsRead)
		require.NoError(t, err)
		return can
	}
	require.True(t, reads())
	require.NoError(t, s.UpdateMemberRoles(as(f.hr), f.hr, wsDefault, uPlain, []string{roleQuiet}, nil), "a Deny is no reason to refuse giving it")
	require.NoError(t, take(f.hr, uPlain), "and taken by someone who reads the doc")

	require.NoError(t, s.UpdateMemberRoles(as(uOwner), uOwner, wsDefault, f.hr, []string{roleQuiet}, nil))
	require.False(t, reads())
	require.ErrorIs(t, take(f.hr, f.hr), apperrs.ErrForbidden)
	require.ErrorIs(t, f.svc.rolesSvc.Delete(as(f.hr), wsDefault, roleQuiet, f.hr), apperrs.ErrForbidden)
	assert.False(t, reads(), "the doc stays closed to them")

	require.NoError(t, take(uOwner, f.hr), "the Owner takes it")
	require.True(t, reads())
	require.NoError(t, f.svc.rolesSvc.Delete(as(f.hr), wsDefault, roleQuiet, f.hr), "a role nobody holds is taken from nobody")

	require.NoError(t, s.UpdateMemberRoles(as(uOwner), uOwner, wsDefault, uPlain, []string{roleOps, roleInside}, nil))
	require.ErrorContains(t, s.UpdateMemberRoles(as(f.hr), f.hr, wsDefault, uPlain, nil, []string{roleOps}), "machines:see on a machine", "what they couldn't give they can't take")
	require.NoError(t, f.svc.rolesSvc.Delete(as(f.hr), wsDefault, roleInside, f.hr), "nor does what it opens in the workspace keep it")
}

// A trashed doc comes back with its rules, so a rule on one is judged as it was before the trash and blocks nobody who
// could read it.
func TestRoles_ARuleOnATrashedDoc_IsJudgedAsBeforeTheTrash(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	require.NoError(t, f.doors(f.hr, roleQuiet)["to a member"]())
	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), f.doc))
	require.NoError(t, f.svc.rolesSvc.Delete(as(f.hr), wsDefault, roleQuiet, f.hr))
}

// A Deny goes with what it is on, and one an older version left behind keeps nobody from taking the role; when the rules
// can't be read, the role stays.
func TestRoles_WhoseDenyIsOnSomethingDeleted_AreTaken(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	migrated.PlantsBrokenRows(t) // rules an older version left on what it deleted
	ctx := t.Context()
	kinds := map[string]string{"channel": "ch-far", "play": "play-far", "doc": "d-far", "folder": "f-far", "stack": "s-far", "project": "p-far", "machine": "m-1"}
	f.rule(t, "doc", f.doc, access.Targets{RoleIDs: []string{roleQuiet}}, access.StateFallback, permissions.DocsRead)
	require.NoError(t, f.doors(uOwner, roleQuiet)["to a member"]())
	take := func() error {
		return f.svc.tenancySvc.UpdateMemberRoles(as(f.hr), f.hr, wsDefault, uPlain, nil, []string{roleQuiet})
	}
	rules := func(kind, id string) (n int) {
		require.NoError(t, f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM permission_overwrites WHERE resource_type = ? AND resource_id = ?`, kind, id).Scan(&n))
		return n
	}
	f.rule(t, "channel", "ch-far", access.Targets{RoleIDs: []string{roleQuiet}}, access.StateDeny, permissions.ChannelsPost)
	f.rule(t, "play", "play-far", access.Targets{RoleIDs: []string{roleQuiet}}, access.StateDeny, permissions.PlaysRun)
	require.ErrorIs(t, take(), apperrs.ErrForbidden)
	_, err := f.svc.chatSvc.DeleteChannel(as(uOwner), "ch-far")
	require.NoError(t, err)
	require.NoError(t, f.svc.playsSvc.Delete(as(uOwner), wsDefault, "play-far"))
	assert.Zero(t, rules("channel", "ch-far"))
	assert.Zero(t, rules("play", "play-far"))

	for _, q := range []string{`DELETE FROM docs WHERE id = 'd-far'`, `DELETE FROM stacks WHERE id = 's-far'`, `DELETE FROM doc_folders WHERE id = 'f-far'`, `DELETE FROM projects WHERE id = 'p-far'`, `DELETE FROM machines WHERE id = 'm-1'`} {
		_, err := f.db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	for kind, id := range kinds {
		require.NoError(t, f.store.Access.SetRole(ctx, kind, id, roleQuiet, nil, grant("docs:lock")))
	}
	_, err = f.db.ExecContext(ctx, `ALTER TABLE permission_overwrites RENAME TO gone`)
	require.NoError(t, err)
	require.Error(t, take(), "a read that fails says nothing about what the role denies")
	_, err = f.db.ExecContext(ctx, `ALTER TABLE gone RENAME TO permission_overwrites`)
	require.NoError(t, err)
	require.NoError(t, take())
}

// A Deny on a play or a channel someone can't see is not theirs to lift by taking the role, as a rule there is not theirs
// to write.
func TestRoles_WhoseRulesDenyOnWhatTheActorCannotSee_AreNotTaken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind, id string
		acts     permissions.Action
		hide     string
		show     string
	}{
		{"play", "play-1", permissions.PlaysWrite,
			`UPDATE roles SET permissions = '["docs:read","members:read","members:write","plays:write"]' WHERE id = 'role-hr'`,
			`UPDATE roles SET permissions = '["docs:read","members:read","members:write","plays:read","plays:write"]' WHERE id = 'role-hr'`},
		{"channel", "ch-1", permissions.ChannelsPost,
			`UPDATE roles SET permissions = '["docs:read","members:read","members:write","channels:post"]' WHERE id = 'role-hr'`,
			`INSERT INTO conversation_participants (conversation_id, user_id, created_at) VALUES ('ch-1', 'u-hr', 1)`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			f := newRoleGiving(t)
			_, err := f.db.Exec(`INSERT INTO plays (id, workspace_id, label, type, created_at, updated_at) VALUES ('play-1', ?, 'Hourly', 'ticket', 1, 1)`, wsDefault)
			require.NoError(t, err)
			_, err = f.db.Exec(`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at, private) VALUES ('ch-1', ?, 'channel', 'ops', ?, 1, 1, 1)`, wsDefault, uOwner)
			require.NoError(t, err)
			require.NoError(t, f.store.Access.SetRole(t.Context(), tc.kind, tc.id, roleQuiet, nil, grant(string(tc.acts))))
			_, err = f.db.Exec(`INSERT INTO conversation_participants (conversation_id, user_id, created_at) VALUES ('ch-1', ?, 1)`, uOwner)
			require.NoError(t, err)
			require.NoError(t, f.doors(uOwner, roleQuiet)["to a member"]())
			take := func() error {
				return f.svc.tenancySvc.UpdateMemberRoles(as(f.hr), f.hr, wsDefault, uPlain, nil, []string{roleQuiet})
			}
			_, err = f.db.Exec(tc.hide)
			require.NoError(t, err)
			require.ErrorContains(t, take(), "on a "+tc.kind)

			_, err = f.db.Exec(tc.show)
			require.NoError(t, err)
			require.NoError(t, take())
		})
	}
}

// Taking a role reads the same number of statements however many things of each kind its rules deny.
func TestStatements_TakingARoleCostsTheSameAtAnyNumberOfRules(t *testing.T) {
	t.Parallel()
	kinds := []struct {
		kind, insert string
		act          permissions.Action
	}{
		{"project", `INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES (?1, ?1, ?1, 50 + ?2, '` + wsDefault + `', 1, 1)`, permissions.ProjectsOpen},
		{"doc", `INSERT INTO docs (id, project_id, folder_id, title, body, version, created_at, updated_at) VALUES (?1, '` + pGeneral + `', (SELECT id FROM doc_folders WHERE project_id = '` + pGeneral + `' AND is_default = 1), ?1, '{"type":"doc","content":[]}', 1, 1, 1 + ?2)`, permissions.DocsRead},
		{"folder", `INSERT INTO doc_folders (id, project_id, name, created_at, updated_at) VALUES (?1, '` + pGeneral + `', ?1, 1, 1 + ?2)`, permissions.DocsRead},
		{"stack", `INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES (?1, '` + pGeneral + `', ?1, ?1, '', 'compose', 1, 1 + ?2)`, permissions.StacksRead},
		{"play", `INSERT INTO plays (id, workspace_id, label, type, created_at, updated_at) VALUES (?1, '` + wsDefault + `', ?1, 'ticket', 1, 1 + ?2)`, permissions.PlaysRead},
		{"channel", `INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES (?1, '` + wsDefault + `', 'channel', ?1, '` + uOwner + `', 1, 1 + ?2)`, permissions.ChannelsRead},
	}
	for _, k := range kinds {
		t.Run(k.kind, func(t *testing.T) {
			t.Parallel()
			cost := func(n int) int64 {
				f, st, db := newCountedFixtureDB(t)
				now := time.Now()
				require.NoError(t, f.store.Roles.Create(t.Context(), &roles.Role{ID: roleOps, WorkspaceID: wsDefault, Name: "Ops", CreatedAt: now, UpdatedAt: now}))
				require.NoError(t, f.store.Access.Set(t.Context(), "project", pGeneral, uManager, grant("projects:open"), nil))
				for i := range n {
					id := fmt.Sprintf("X%d", i)
					_, err := db.Exec(k.insert, id, i)
					require.NoError(t, err)
					require.NoError(t, f.store.Access.SetRole(t.Context(), k.kind, id, roleOps, nil, grant(string(k.act))))
					require.NoError(t, f.store.Access.Set(t.Context(), k.kind, id, uManager, grant(string(k.act)), nil))
				}
				ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uManager}), f.svc.accessSvc.NewMemo())
				st.Reset()
				require.NoError(t, f.svc.accessSvc.RequireRoleRules(ctx, uManager, wsDefault, []string{roleOps}, true))
				return st.Count()
			}
			assert.Equal(t, cost(2), cost(20))
		})
	}
}

// TestPendingInvite_IsHeldToWhatItsSenderMayGiveNow: an invite for someone who has not signed in yet waits for months, so it
// is asked again as they do, like an invitation link, and works again once its sender may give the role again.
func TestPendingInvite_IsHeldToWhatItsSenderMayGiveNow(t *testing.T) {
	t.Parallel()
	for name, happens := range map[string]func(t *testing.T, f roleGiving){
		"its sender left the workspace": func(t *testing.T, f roleGiving) {
			require.NoError(t, f.svc.tenancySvc.RemoveMember(as(uOwner), uOwner, wsDefault, f.hr))
		},
		"its sender's account is disabled": func(t *testing.T, f roleGiving) {
			require.NoError(t, f.svc.authSvc.DisableAccount(as(uOwner), uOwner, f.hr))
		},
		"the role opens a machine now": func(t *testing.T, f roleGiving) {
			f.rule(t, "machine", "m-1", access.Targets{RoleIDs: []string{roleInside}}, access.StateAllow, permissions.MachinesSee, permissions.MachinesShell)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRoleGiving(t)
			pending := func(f roleGiving, sender string) {
				require.NoError(t, f.store.WorkspaceInvites.Upsert(t.Context(), &tenancy.Invite{WorkspaceID: wsDefault, Login: "later", RoleID: roleInside, InvitedBy: sender, CreatedAt: time.Now()}))
			}
			pending(f, f.hr)
			happens(t, f)

			require.NoError(t, f.svc.tenancySvc.ResolvePendingInvites(t.Context(), "later", "u-new"))

			_, err := f.svc.tenancySvc.MemberRoleID(as(uOwner), wsDefault, "u-new")
			require.ErrorIs(t, err, apperrs.ErrNotFound)

			pending(f, uOwner)
			require.NoError(t, f.svc.tenancySvc.ResolvePendingInvites(t.Context(), "later", "u-new"))
			held, err := f.svc.tenancySvc.MemberRoleID(as(uOwner), wsDefault, "u-new")
			require.NoError(t, err)
			assert.Equal(t, roleInside, held)
		})
	}
}
