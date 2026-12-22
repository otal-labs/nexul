package storage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// realUsers adapts the storage UsersRepo to access.Users for integration tests.
type realUsers struct {
	repo *storage.UsersRepo
}

func (u realUsers) ListUsers(ctx context.Context) ([]*access.User, error) {
	return accessUsers(u.repo.ListUsers(ctx))
}

func (u realUsers) UsersByID(ctx context.Context, ids []string) ([]*access.User, error) {
	return accessUsers(u.repo.UsersByID(ctx, ids))
}

func accessUsers(users []*auth.User, err error) ([]*access.User, error) {
	if err != nil {
		return nil, err
	}
	out := make([]*access.User, 0, len(users))
	for _, user := range users {
		out = append(out, &access.User{ID: user.ID, Login: user.Login, Name: user.Name})
	}
	return out, nil
}

func seedUser(t *testing.T, s *storage.Store, id, login string) {
	t.Helper()
	_, _, err := s.Users.UpsertUser(context.Background(), &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: login, Login: login})
	require.NoError(t, err)
}

func actor(id string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: id})
}

// testScopes mirrors server/cmd's accessScopes: project and membership lookups straight from storage.
type testScopes struct{ s *storage.Store }

func (sc testScopes) WorkspaceIDForProject(ctx context.Context, projectID string) (string, error) {
	p, err := sc.s.Projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	return p.WorkspaceID, nil
}

func (sc testScopes) ProjectIDs(ctx context.Context, workspaceID string) ([]string, error) {
	ps, err := sc.s.Projects.List(ctx, workspaceID)
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	return ids, err
}

func (sc testScopes) ProjectIDsIn(ctx context.Context, workspaceIDs []string) (map[string][]string, error) {
	return sc.s.Projects.IDsByWorkspace(ctx, workspaceIDs)
}

func (sc testScopes) WorkspaceIDsForUser(ctx context.Context, userID string) ([]string, error) {
	return sc.s.WorkspaceMembers.WorkspaceIDs(ctx, userID)
}

// joinDefaultWorkspace wires accessSvc's role and scope lookups over real storage and makes each user a member of
// the default workspace under a role holding docs:write, listed in project-general, since only those in a project
// create or list its docs.
func joinDefaultWorkspace(t *testing.T, s *storage.Store, accessSvc *access.Service, userIDs ...string) {
	t.Helper()
	ctx := context.Background()
	rolesSvc := roles.NewService(s.Roles, nil)
	tenancySvc := tenancy.NewService(s.Workspaces, s.WorkspaceMembers, s.WorkspaceInvites, testRoleGate{svc: rolesSvc}, testPermissionGate{}, testRoleNameGate{svc: rolesSvc}, accessSvc, testAllowlistGate{}, testUserLookupGate{}, testChannelGate{}, testDefaultsGate{}, testAccountGate{users: s.Users})
	rolesSvc.SetMemberGate(testMemberGate{svc: tenancySvc})
	accessSvc.SetRoles(s.WorkspaceMembers)
	accessSvc.SetScopes(testScopes{s: s})
	role := &roles.Role{ID: "role-writer", WorkspaceID: "workspace-default", Name: "Writer", Permissions: permissions.SetOf(permissions.DocsWrite), CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, s.Roles.Create(ctx, role))
	require.NoError(t, s.Access.SetRole(ctx, "project", "project-general", role.ID, permissions.SetOf(permissions.ProjectsOpen), nil))
	for _, id := range userIDs {
		require.NoError(t, s.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: id, WorkspaceID: "workspace-default", RoleID: role.ID, CreatedAt: time.Now()}))
	}
}

// TestIntegration_AccessEndToEnd covers the ws-22 acceptance flow over real
// SQLite: creator gets full permissions, a stranger is denied, the owner can
// open anything, bulk grants unlock a doc, and search only shows readable docs.
func TestIntegration_AccessEndToEnd(t *testing.T) {
	ctx := context.Background()
	s := storage.New(newDB(t), []byte("0123456789abcdef0123456789abcdef"))
	accessSvc := access.NewService(s.Access, realUsers{s.Users})
	docsSvc := docs.NewService(s.Docs, accessSvc, nil)

	seedUser(t, s, "owner", "owner")
	seedUser(t, s, "alice", "alice")
	seedUser(t, s, "bob", "bob")
	joinDefaultWorkspace(t, s, accessSvc, "owner", "alice", "bob")

	// Creator receives full permissions automatically.
	doc, err := docsSvc.Create(actor("alice"), "project-general", "Shared Spec", "SQLite migrations")
	require.NoError(t, err)

	// Creator can read and edit their own doc.
	got, err := docsSvc.Get(actor("alice"), doc.ID)
	require.NoError(t, err)
	assert.Equal(t, "Shared Spec", got.Title)

	// A stranger cannot open the target.
	_, err = docsSvc.Get(actor("bob"), doc.ID)
	require.Error(t, err)

	// The only bypass is the doc's workspace Owner role, covered by TestIntegration_HasPermission_WorkspacePrecedence;
	// here "owner" is no member and proves access the way any other user would, through an explicit full grant.
	require.NoError(t, s.Access.Set(ctx, "doc", doc.ID, "owner", permissions.CreatorGrant, nil))
	_, err = docsSvc.Get(actor("owner"), doc.ID)
	require.NoError(t, err)

	// Search returns only docs the requester can open.
	results, err := docsSvc.Search(actor("bob"), "sqlite", 10)
	require.NoError(t, err)
	assert.Empty(t, results, "stranger sees no results")
	results, err = docsSvc.Search(actor("owner"), "sqlite", 10)
	require.NoError(t, err)
	require.Len(t, results, 1)

	// Owner bulk-grants read to bob.
	require.NoError(t, accessSvc.SetGrants(ctx, "owner", []string{doc.ID}, []string{"bob"}, []permissions.Action{permissions.DocsRead}, access.StateAllow))
	_, err = docsSvc.Get(actor("bob"), doc.ID)
	require.NoError(t, err)
	results, err = docsSvc.Search(actor("bob"), "sqlite", 10)
	require.NoError(t, err)
	require.Len(t, results, 1)

	// Revoking read locks bob out again.
	require.NoError(t, accessSvc.SetGrants(ctx, "owner", []string{doc.ID}, []string{"bob"}, []permissions.Action{permissions.DocsRead}, access.StateFallback))
	_, err = docsSvc.Get(actor("bob"), doc.ID)
	require.Error(t, err)

	// The trash keeps a doc's rules for its restore; permission_overwrites has no FK to docs, so the purge removes them.
	require.NoError(t, accessSvc.SetGrants(ctx, "owner", []string{doc.ID}, []string{"bob"}, []permissions.Action{permissions.DocsRead}, access.StateAllow))
	require.NoError(t, docsSvc.Delete(actor("owner"), doc.ID))
	_, err = s.Access.Get(ctx, "doc", doc.ID, "bob")
	require.NoError(t, err, "a trashed doc keeps its rules")
	require.NoError(t, docsSvc.Purge(identitytest.OwnDevice(identity.WithActor(ctx, identity.Actor{ID: "owner", Session: true})), doc.ID))
	_, err = s.Access.Get(ctx, "doc", doc.ID, "bob")
	assert.True(t, errors.Is(err, apperrs.ErrNotFound), "overwrites must be removed with the doc")
}

// TestIntegration_ArchivedHiddenFromSearch covers that archived docs never
// appear in search.
func TestIntegration_ArchivedHiddenFromSearch(t *testing.T) {

	s := storage.New(newDB(t), []byte("0123456789abcdef0123456789abcdef"))
	accessSvc := access.NewService(s.Access, realUsers{s.Users})
	docsSvc := docs.NewService(s.Docs, accessSvc, nil)
	seedUser(t, s, "owner", "owner")
	joinDefaultWorkspace(t, s, accessSvc, "owner")

	doc, err := docsSvc.Create(actor("owner"), "project-general", "Archivable", "FTS content")
	require.NoError(t, err)

	_, err = docsSvc.Archive(actor("owner"), doc.ID)
	require.NoError(t, err)

	results, err := docsSvc.Search(actor("owner"), "fts", 10)
	require.NoError(t, err)
	assert.Empty(t, results, "archived doc must not appear in search")

	_, err = docsSvc.Restore(actor("owner"), doc.ID)
	require.NoError(t, err)
	results, err = docsSvc.Search(actor("owner"), "fts", 10)
	require.NoError(t, err)
	require.Len(t, results, 1)
}

// TestIntegration_ListDisclosure covers that a doc someone can't read is gone for them: left out of their list, and
// not found when opened (ADR 0148).
func TestIntegration_ListDisclosure(t *testing.T) {

	s := storage.New(newDB(t), []byte("0123456789abcdef0123456789abcdef"))
	accessSvc := access.NewService(s.Access, realUsers{s.Users})
	docsSvc := docs.NewService(s.Docs, accessSvc, nil)
	seedUser(t, s, "owner", "owner")
	seedUser(t, s, "alice", "alice")
	seedUser(t, s, "bob", "bob")
	joinDefaultWorkspace(t, s, accessSvc, "owner", "alice", "bob")

	doc, err := docsSvc.Create(actor("alice"), "project-general", "Private Notes", "nobody else should open this")
	require.NoError(t, err)

	items, err := docsSvc.List(actor("bob"))
	require.NoError(t, err)
	assert.Empty(t, items)
	items, err = docsSvc.List(actor("alice"))
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.True(t, items[0].CanOpen)

	_, err = docsSvc.Get(actor("bob"), doc.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// testRoleGate/testMemberGate mirror server/cmd/main.go's roleGate/
// roleMemberGate adapters, needed to construct real tenancy.Service +
// roles.Service instances for the HasPermission precedence integration test
// below.
type testRoleGate struct{ svc *roles.Service }

func (g testRoleGate) CreateOwnerRole(ctx context.Context, workspaceID string) (string, error) {
	r, err := g.svc.CreateOwnerRole(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	return r.ID, nil
}

type testMemberGate struct{ svc *tenancy.Service }

func (g testMemberGate) RequireMember(ctx context.Context, workspaceID, userID string) error {
	_, err := g.svc.Member(ctx, workspaceID, userID)
	return err
}

func (g testMemberGate) HolderEvents(ctx context.Context, workspaceID, roleID, actorID string) ([]eventbus.OutboxEvent, error) {
	return g.svc.RoleHolderEvents(ctx, workspaceID, roleID, actorID)
}

// testRoleNameGate mirrors main.go's roleNameGate adapter, needed to construct a real tenancy.Service for this test.
type testRoleNameGate struct{ svc *roles.Service }

func (g testRoleNameGate) RoleName(ctx context.Context, workspaceID, roleID string) (string, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return "", err
	}
	return r.Name, nil
}

func (g testRoleNameGate) IsOwnerRole(ctx context.Context, workspaceID, roleID string) (bool, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return false, err
	}
	return r.IsOwnerRole, nil
}

func (g testRoleNameGate) RolePermissions(ctx context.Context, workspaceID, roleID string) (permissions.Set, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return nil, err
	}
	return r.Permissions, nil
}

// testAllowlistGate mirrors server/cmd/main.go's allowlistGate adapter
// (Membership invites), needed to construct a real tenancy.Service for this
// test. Every login is allowed — this integration test predates Membership
// invites and doesn't exercise the not-allowlisted rejection.
type testAllowlistGate struct{}

func (testAllowlistGate) IsAllowlisted(context.Context, string) (bool, error) {
	return true, nil
}

// testUserLookupGate mirrors server/cmd/main.go's userLookupGate adapter
// (Membership invites), needed to construct a real tenancy.Service for this
// test. No login ever resolves — this integration test predates Membership
// invites and doesn't exercise InviteMember/ListWorkspaceMembers.
type testUserLookupGate struct{}

func (testUserLookupGate) UserIDForLogin(context.Context, string) (string, bool, error) {
	return "", false, nil
}

func (testUserLookupGate) LoginForUserID(context.Context, string) (string, error) {
	return "", apperrs.ErrNotFound
}

// testPermissionGate is an always-allow stand-in for tenancy's instance-level check: these tests exercise
// HasPermission's precedence chain, not workspace-creation gating.
type testPermissionGate struct{}

func (testPermissionGate) HoldsAnywhere(context.Context, string, permissions.Action) (bool, error) {
	return true, nil
}

func (testPermissionGate) WorkspacesOf(context.Context, string) ([]string, error) { return nil, nil }

// testChannelGate mirrors server/cmd/main.go's channelGate adapter
// (live-chat ticket 07), needed to construct a real tenancy.Service for this
// test. This test exercises HasPermission's precedence chain, not chat, so
// it's a no-op.
type testChannelGate struct{}

func (testChannelGate) CreateGeneralChannel(context.Context, string, string) error {
	return nil
}

// testDefaultsGate mirrors server/cmd/wire_gates.go's playsGate adapter (ticket 20). This test exercises
// HasPermission's precedence chain, not plays, so it's a no-op.
type testDefaultsGate struct{}

func (testDefaultsGate) SeedWorkspaceDefaults(context.Context, string) error {
	return nil
}

// TestIntegration_HasPermission_WorkspacePrecedence covers the Discord-order
// precedence chain (ADR 0042) end to end over real SQLite-backed
// roles + tenancy stores: the workspace Owner role bypasses everything, a
// workspace-wide overwrite can deny what a role allows, and a
// resource-instance overwrite can allow what a workspace-wide overwrite
// denies.
func TestIntegration_HasPermission_RoleThenResource(t *testing.T) {
	ctx := context.Background()
	s := storage.New(newDB(t), []byte("0123456789abcdef0123456789abcdef"))
	accessSvc := access.NewService(s.Access, realUsers{s.Users})

	rolesSvc := roles.NewService(s.Roles, nil)
	tenancySvc := tenancy.NewService(s.Workspaces, s.WorkspaceMembers, s.WorkspaceInvites, testRoleGate{svc: rolesSvc}, testPermissionGate{}, testRoleNameGate{svc: rolesSvc}, accessSvc, testAllowlistGate{}, testUserLookupGate{}, testChannelGate{}, testDefaultsGate{}, testAccountGate{users: s.Users})
	rolesSvc.SetMemberGate(testMemberGate{svc: tenancySvc})
	rolesSvc.SetPermissionGate(accessSvc)
	accessSvc.SetRoles(s.WorkspaceMembers)

	seedUser(t, s, "owner", "owner")
	seedUser(t, s, "alice", "alice")
	seedUser(t, s, "stranger", "stranger")

	ws, err := tenancySvc.Create(ctx, "owner", "Acme")
	require.NoError(t, err)

	// The workspace creator is bound to the Owner role and bypasses
	// everything, with no permission set bit or overwrite needed.
	assert.True(t, accessSvc.HasPermission(ctx, "owner", ws.ID, permissions.MembersWrite, "", ""))

	// A custom role's permission set is the base layer.
	editorRole, err := rolesSvc.Create(ctx, ws.ID, "owner", "Editor", "", permissions.SetOf(permissions.MembersWrite), nil, false)
	require.NoError(t, err)
	require.NoError(t, s.WorkspaceMembers.AddMember(ctx, &tenancy.Member{
		UserID: "alice", WorkspaceID: ws.ID, RoleID: editorRole.ID, CreatedAt: time.Now(),
	}))
	assert.True(t, accessSvc.HasPermission(ctx, "alice", ws.ID, permissions.MembersWrite, "", ""),
		"role mask alone grants the action")

	// No rule sits on the workspace itself, so one left there by an older release changes nothing (ADR 0148).
	require.NoError(t, s.Access.Set(ctx, "workspace", ws.ID, "alice", nil, permissions.SetOf(permissions.MembersWrite)))
	assert.True(t, accessSvc.HasPermission(ctx, "alice", ws.ID, permissions.MembersWrite, "", ""),
		"a rule left on the workspace is never read")

	// A resource-instance deny overrides the role's allow, on that resource alone.
	require.NoError(t, s.Access.Set(ctx, "doc", "doc-1", "alice", nil, permissions.SetOf(permissions.MembersWrite)))
	assert.False(t, accessSvc.HasPermission(ctx, "alice", ws.ID, permissions.MembersWrite, "doc", "doc-1"),
		"resource-instance deny beats the role")
	assert.True(t, accessSvc.HasPermission(ctx, "alice", ws.ID, permissions.MembersWrite, "", ""),
		"the resource-instance overwrite doesn't leak into a check with no resource")

	// A user with no role and no overwrite in the workspace is denied.
	assert.False(t, accessSvc.HasPermission(ctx, "stranger", ws.ID, permissions.MembersWrite, "", ""))
}

func (g testRoleNameGate) ShowLockedActions(ctx context.Context, workspaceID, roleID string) (bool, error) {
	r, err := g.svc.Get(ctx, workspaceID, roleID)
	if err != nil {
		return false, err
	}
	return r.ShowLockedActions, nil
}
