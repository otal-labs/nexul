package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// roleGiving is a workspace where HR runs its people and Ops holds nothing by itself: its rules allow a project and a
// machine, and Quiet's deny a doc.
type roleGiving struct {
	permFixture
	hr string
}

const (
	roleOps   = "role-ops"
	roleQuiet = "role-quiet"
)

func newRoleGiving(t *testing.T) roleGiving {
	t.Helper()
	f := newPermFixture(t)
	ctx, now, hr := t.Context(), time.Now(), "u-hr"
	for _, id := range []string{hr, "u-new"} {
		_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: id})
		require.NoError(t, err)
	}
	require.NoError(t, f.store.Allowlist.Add(ctx, "u-new"))
	for _, r := range []*roles.Role{
		{ID: "role-hr", Name: "HR", Permissions: grant("members:read", "members:write", "roles:write", "roles:delete", "docs:read", "tickets:read")},
		{ID: roleOps, Name: "Ops"},
		{ID: roleQuiet, Name: "Quiet"},
	} {
		r.WorkspaceID, r.CreatedAt, r.UpdatedAt = wsDefault, now, now
		require.NoError(t, f.store.Roles.Create(ctx, r))
	}
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: hr, WorkspaceID: wsDefault, RoleID: "role-hr", CreatedAt: now}))
	_, err := f.db.Exec(`INSERT INTO machines (id, name, stack_root, reported_hostname, first_seen, last_seen) VALUES ('m-1', 'edge', '/data/nexul', 'edge', 1, 1)`)
	require.NoError(t, err)
	rf := roleGiving{permFixture: f, hr: hr}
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
		"to themselves":       func() error { return s.UpdateMemberRoles(ctx, actor, wsDefault, actor, []string{roleID}, nil) },
		"to a member":         func() error { return s.UpdateMemberRoles(ctx, actor, wsDefault, uPlain, []string{roleID}, nil) },
		"to an account":       func() error { return s.AddMember(ctx, actor, wsDefault, "u-new", roleID) },
		"to a pending invite": func() error { return s.InviteMember(ctx, actor, wsDefault, "u-new", roleID) },
		"through a link": func() error {
			_, err := f.svc.invitationSvc.Create(ctx, actor, tenancy.CreateInvitationInput{Grants: []*tenancy.InvitationGrant{{WorkspaceID: wsDefault, RoleID: roleID}}})
			return err
		},
		"as what a first single sign-on gives": func() error { return mayGiveJoinRole(f.svc.tenancySvc)(ctx, roleID) },
	}
}

// Nobody gives a role whose rules open what they don't hold there (ADR 0148), whichever way they give it.
func TestRoles_WhoseRulesOpenMoreThanTheGiverHolds_AreNotGiven(t *testing.T) {
	t.Parallel()
	for name := range newRoleGiving(t).doors("u-hr", roleOps) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRoleGiving(t)
			_, err := f.store.Settings.Set(t.Context(), "https://nexul.example.com")
			require.NoError(t, err)

			err = f.doors(f.hr, roleOps)[name]()
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			assert.Contains(t, err.Error(), "machines:see on a machine", "it says what is missing")
			assert.NotContains(t, err.Error(), "edge", "and never names what they can't see")

			require.NoError(t, f.doors(uOwner, roleOps)[name](), "the Owner is never refused")
			f = newRoleGiving(t)
			_, err = f.store.Settings.Set(t.Context(), "https://nexul.example.com")
			require.NoError(t, err)
			f.rule(t, "machine", "m-1", access.Targets{UserIDs: []string{f.hr}}, access.StateAllow, permissions.MachinesSee, permissions.MachinesShell)
			require.NoError(t, f.doors(f.hr, roleOps)[name](), "someone who holds it there may")
		})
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
	require.NoError(t, s.UpdateMemberRoles(as(f.hr), f.hr, wsDefault, uPlain, []string{roleQuiet}, nil), "a Deny opens nothing, so the role is freely given")
	require.NoError(t, take(f.hr, uPlain), "and taken by someone who reads the doc")

	require.NoError(t, s.UpdateMemberRoles(as(uOwner), uOwner, wsDefault, f.hr, []string{roleQuiet}, nil))
	require.False(t, reads())
	require.ErrorIs(t, take(f.hr, f.hr), apperrs.ErrForbidden)
	require.ErrorIs(t, f.svc.rolesSvc.Delete(as(f.hr), wsDefault, roleQuiet, f.hr), apperrs.ErrForbidden)
	assert.False(t, reads(), "the doc stays closed to them")

	require.NoError(t, take(uOwner, f.hr), "the Owner takes it")
	require.True(t, reads())
	require.NoError(t, f.svc.rolesSvc.Delete(as(f.hr), wsDefault, roleQuiet, f.hr), "a role nobody holds is taken from nobody")
}

// A trashed doc comes back with its rules, so a rule on one is judged as it was before the trash and blocks nobody who
// could read it.
func TestRoles_ARuleOnATrashedDoc_IsJudgedAsBeforeTheTrash(t *testing.T) {
	t.Parallel()
	f := newRoleGiving(t)
	f.rule(t, "doc", f.doc, access.Targets{RoleIDs: []string{roleQuiet}}, access.StateAllow, permissions.DocsRead)
	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), f.doc))
	require.NoError(t, f.doors(f.hr, roleQuiet)["to a member"]())
}

// Giving a role reads the same number of statements however many projects and docs its rules open.
func TestStatements_GivingARoleCostsTheSameAtAnyNumberOfRules(t *testing.T) {
	t.Parallel()
	cost := func(n int) int64 {
		f, st, db := newCountedFixtureDB(t)
		now := time.Now()
		require.NoError(t, f.store.Roles.Create(t.Context(), &roles.Role{ID: roleOps, WorkspaceID: wsDefault, Name: "Ops", CreatedAt: now, UpdatedAt: now}))
		for i := range n {
			project, doc := fmt.Sprintf("p-%d", i), fmt.Sprintf("d-%d", i)
			_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, 1)`, project, project, fmt.Sprintf("P%d", i), i+50, wsDefault)
			require.NoError(t, err)
			require.NoError(t, f.store.Docs.Create(t.Context(), &docs.Doc{ID: doc, ProjectID: pGeneral, Title: doc, Body: `{"type":"doc","content":[]}`, Version: 1, CreatedAt: now, UpdatedAt: now}))
			require.NoError(t, f.store.Access.SetRole(t.Context(), "project", project, roleOps, grant("projects:open"), nil))
			require.NoError(t, f.store.Access.SetRole(t.Context(), "doc", doc, roleOps, grant("docs:read"), nil))
			require.NoError(t, f.store.Access.Set(t.Context(), "project", project, uManager, grant("projects:open"), nil))
			require.NoError(t, f.store.Access.Set(t.Context(), "doc", doc, uManager, grant("docs:read"), nil))
		}
		ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uManager}), f.svc.accessSvc.NewMemo())
		st.Reset()
		require.NoError(t, f.svc.accessSvc.RequireRoleRules(ctx, uManager, wsDefault, []string{roleOps}, true))
		return st.Count()
	}
	assert.Equal(t, cost(2), cost(20))
}
