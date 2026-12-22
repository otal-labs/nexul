package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// rolesOneByOne and scopesOneByOne refuse the reads that answer for every workspace at once, so each check reads its own
// workspace, as every check did before those reads.
type rolesOneByOne struct{ *storage.WorkspaceMembersRepo }

func (rolesOneByOne) MemberRolesIn(context.Context, string, []string) (map[string]access.RoleInfo, error) {
	return nil, errors.New("one workspace at a time")
}

type scopesOneByOne struct{ accessScopes }

func (scopesOneByOne) ProjectIDsIn(context.Context, []string) (map[string][]string, error) {
	return nil, errors.New("one workspace at a time")
}

// writesMeanwhile runs a write between a request's read of the projects and what it reads next.
type writesMeanwhile struct {
	accessScopes
	next *func()
}

func (s writesMeanwhile) ProjectIDsIn(ctx context.Context, workspaceIDs []string) (map[string][]string, error) {
	in, err := s.accessScopes.ProjectIDsIn(ctx, workspaceIDs)
	if write := *s.next; write != nil {
		*s.next = nil
		write()
	}
	return in, err
}

// manyWorkspaces is a few workspaces, each with an Owner role and two other roles, and each but the last with two
// projects and a stack.
type manyWorkspaces struct {
	db         *sql.DB
	store      *storage.Store
	svc        *coreServices
	oneByOne   *coreServices
	workspaces []string
	roles      []string
	projects   []string
	stacks     []string
	areas      []string
	meanwhile  func()
}

const uMany = "u-many"

func newManyWorkspaces(t *testing.T) *manyWorkspaces {
	t.Helper()
	ctx, now := t.Context(), time.Now()
	db := migrated.DB(t)
	w := &manyWorkspaces{db: db}
	w.svc, w.store = wiredOver(t, db)
	w.svc.accessSvc.SetScopes(writesMeanwhile{accessScopes{projects: w.store.Projects, members: w.store.WorkspaceMembers}, &w.meanwhile})
	var other *storage.Store
	w.oneByOne, other = wiredOver(t, db)
	w.oneByOne.accessSvc.SetRoles(rolesOneByOne{other.WorkspaceMembers})
	w.oneByOne.accessSvc.SetScopes(scopesOneByOne{accessScopes{projects: other.Projects, members: other.WorkspaceMembers}})
	_, err := db.ExecContext(ctx, `INSERT INTO users (id, login, created_at, updated_at) VALUES (?, ?, 1, 1), ('u-else', 'u-else', 1, 1)`, uMany, uMany)
	require.NoError(t, err)
	for i := range 4 {
		ws := wsDefault
		if i > 0 {
			ws = fmt.Sprintf("ws-%d", i)
			require.NoError(t, w.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: ws, Name: ws, Slug: ws, CreatedAt: now, UpdatedAt: now}))
		}
		w.workspaces = append(w.workspaces, ws)
		for _, name := range []string{"Owner", "A", "B"} {
			role := &roles.Role{ID: fmt.Sprintf("role-%d-%s", i, name), WorkspaceID: ws, Name: name, IsOwnerRole: name == "Owner", CreatedAt: now, UpdatedAt: now}
			require.NoError(t, w.store.Roles.Create(ctx, role))
			w.roles = append(w.roles, role.ID)
		}
		if i == 3 {
			continue
		}
		for n := range 2 {
			id := fmt.Sprintf("p-%d-%d", i, n)
			require.NoError(t, w.store.Projects.Create(ctx, &workspace.Project{ID: id, Name: id, Prefix: fmt.Sprintf("P%d%d", i, n), WorkspaceID: ws, CreatedAt: now, UpdatedAt: now}))
			w.projects = append(w.projects, id)
		}
		stack := fmt.Sprintf("s-%d", i)
		require.NoError(t, w.store.Stacks.Create(ctx, &deploy.Stack{ID: stack, ProjectID: fmt.Sprintf("p-%d-0", i), Name: stack, Slug: stack, Machine: "m1", CreatedAt: now, UpdatedAt: now}))
		w.stacks = append(w.stacks, stack)
	}
	for _, a := range w.svc.accessSvc.InstanceAreas() {
		w.areas = append(w.areas, a.Key)
	}
	return w
}

// reset leaves nobody in a workspace and no rule, so each case starts alike.
func (w *manyWorkspaces) reset(t require.TestingT) {
	for _, stmt := range []string{`DELETE FROM permission_overwrites`, `DELETE FROM member_roles`, `DELETE FROM workspace_members`, `UPDATE workspaces SET archived_at = NULL`} {
		_, err := w.db.ExecContext(context.Background(), stmt)
		require.NoError(t, err)
	}
}

func (w *manyWorkspaces) rolesOf(i int) []string { return w.roles[3*i : 3*i+3] }

func someOf(roles []string) *rapid.Generator[[]string] {
	return rapid.SliceOfNDistinct(rapid.SampledFrom(roles), 0, 3, rapid.ID[string])
}

// join makes uMany a member of the ith workspace, with none, some or all of its roles.
func (w *manyWorkspaces) join(t *rapid.T, i int) error {
	m := &tenancy.Member{UserID: uMany, WorkspaceID: w.workspaces[i], RoleIDs: someOf(w.rolesOf(i)).Draw(t, "roles"), CreatedAt: time.Now()}
	if len(m.RoleIDs) > 0 {
		m.RoleID = m.RoleIDs[0]
	}
	return w.store.WorkspaceMembers.AddMember(context.Background(), m)
}

// change is one write that may change what uMany holds: a role given or taken, a membership, a role's permissions, a
// rule, or a workspace archived.
func (w *manyWorkspaces) change(t *rapid.T) {
	ctx, now := context.Background(), time.Now()
	i := rapid.IntRange(0, len(w.workspaces)-1).Draw(t, "workspace")
	ws, theirs := w.workspaces[i], w.rolesOf(i)
	_, err := w.store.WorkspaceMembers.Member(ctx, ws, uMany)
	member := err == nil
	kind := rapid.SampledFrom([]string{"membership", "membership", "roles", "permissions", "rule", "rule", "rule", "rule", "rule", "archive"}).Draw(t, "kind")
	switch {
	case kind == "membership" && !member:
		err = w.join(t, i)
	case kind == "membership":
		err = w.store.WorkspaceMembers.RemoveMember(ctx, ws, uMany)
	case kind == "roles" && member:
		err = w.store.WorkspaceMembers.ChangeRoles(ctx, ws, uMany, nil, someOf(theirs).Draw(t, "taken"))
	case kind == "permissions":
		n := rapid.IntRange(1, 2).Draw(t, "role")
		err = w.store.Roles.Update(ctx, &roles.Role{ID: theirs[n], WorkspaceID: ws, Name: []string{"Owner", "A", "B"}[n], Permissions: drawSet(t, "permissions"), UpdatedAt: now})
	case kind == "rule":
		err = w.rule(t)
	case kind == "archive" && ws != wsDefault:
		var at *time.Time
		if rapid.Bool().Draw(t, "archived") {
			at = &now
		}
		err = w.store.Workspaces.SetArchived(ctx, ws, at, now)
	default:
		return
	}
	if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrConflict) {
		return // nothing to clear or undo, or a member already of a workspace that is archived
	}
	require.NoError(t, err, kind)
}

// rule writes a rule on a project, a stack or an instance area, for uMany or a role of any workspace.
func (w *manyWorkspaces) rule(t *rapid.T) error {
	on := rapid.SampledFrom([]string{"project", "project", "project", "stack", "instance_area"}).Draw(t, "on")
	id := rapid.SampledFrom(map[string][]string{"project": w.projects, "stack": w.stacks, "instance_area": w.areas}[on]).Draw(t, "id")
	allow, deny := drawSet(t, "allow"), drawSet(t, "deny")
	if on == "project" && rapid.Bool().Draw(t, "listed") {
		allow = allow.With(permissions.ProjectsOpen)
	}
	deny = permissions.SetOf(slices.DeleteFunc(deny.Actions(), func(a permissions.Action) bool { return allow.Has(a) })...)
	if rapid.Bool().Draw(t, "for a role") {
		// Mostly a role of the entity's own workspace, the only kind the use-cases store.
		of := w.roles
		if n := slices.Index(w.projects, id); n >= 0 && rapid.IntRange(0, 4).Draw(t, "of any workspace") > 0 {
			of = w.rolesOf(n / 2)[1:]
		}
		return w.store.Access.SetRole(context.Background(), on, id, rapid.SampledFrom(of).Draw(t, "role"), allow, deny)
	}
	return w.store.Access.Set(context.Background(), on, id, uMany, allow, deny)
}

// asked is the actions the property asks about: some a project settles, some an instance area does.
var asked = []permissions.Action{permissions.TicketsRead, permissions.StacksRead, permissions.DeploysRead, permissions.ProjectsCreate,
	permissions.AccountsRead, permissions.InstanceRead, permissions.MachinesCreate, permissions.ConnectorsWrite, permissions.AutomationsRead}

func drawSet(t *rapid.T, label string) permissions.Set {
	return permissions.SetOf(rapid.SliceOfNDistinct(rapid.SampledFrom(asked), 0, 4, rapid.ID[permissions.Action]).Draw(t, label)...)
}

// answers is all a check over every workspace says of uMany, refusals with their words, in order.
func (w *manyWorkspaces) answers(ctx context.Context, svc *coreServices, actions []permissions.Action) string {
	var out strings.Builder
	say := func(what string, answer ...any) { fmt.Fprintln(&out, what, fmt.Sprintf("%+v", answer)) }
	a := svc.accessSvc
	held, err := a.PermissionsAnywhere(ctx, uMany)
	say("anywhere", held, err)
	in, err := a.WorkspacesOf(ctx, uMany)
	say("in", in, err)
	for _, action := range actions {
		say(string(action)+" required", a.RequireAnywhere(ctx, action))
		workspaces, err := a.WorkspacesWith(ctx, action)
		say(string(action)+" workspaces", workspaces, err)
		projects, all, err := a.CallerProjects(ctx, action)
		say(string(action)+" projects", projects, all, err)
		stacks, all, err := a.CallerStacks(ctx, "", action)
		say(string(action)+" stacks", stacks, all, err)
	}
	for _, role := range w.roles {
		holds, err := a.HoldsRole(ctx, uMany, role)
		say(role, holds, err)
	}
	return out.String()
}

// callers is uMany as each credential brings them: their own session, a token held to some projects, and someone viewing
// Nexul as them in one workspace.
func (w *manyWorkspaces) callers() []identity.Actor {
	return []identity.Actor{
		{ID: uMany, Session: true},
		{ID: uMany, Projects: []string{w.projects[0], w.projects[3]}},
		{ID: uMany, Viewer: &identity.ViewerRef{ID: "u-else", WorkspaceID: w.workspaces[1]}},
	}
}

// TestManyWorkspaces_OneReadAnswersAsOneByOneDid: whatever someone holds in however many workspaces, and whatever is
// written meanwhile, reading all their workspaces at once answers as reading each did, in a new request and in one whose
// memo has lived through every write.
func TestManyWorkspaces_OneReadAnswersAsOneByOneDid(t *testing.T) {
	t.Parallel()
	w := newManyWorkspaces(t)
	rapid.Check(t, func(rt *rapid.T) {
		w.reset(rt)
		caller := identity.WithActor(context.Background(), rapid.SampledFrom(w.callers()).Draw(rt, "caller"))
		// Which projects they are in at all, and what they may do there.
		actions := append(rapid.SliceOfNDistinct(rapid.SampledFrom(asked), 2, 2, rapid.ID[permissions.Action]).Draw(rt, "asked"), permissions.Member)
		kept := access.WithMemo(caller, w.svc.accessSvc.NewMemo())
		for _, i := range rapid.SliceOfNDistinct(rapid.IntRange(0, 3), 2, 4, rapid.ID[int]).Draw(rt, "in") {
			require.NoError(rt, w.join(rt, i))
			if i < 3 {
				lets := rapid.SampledFrom(w.rolesOf(i)[1:]).Draw(rt, "lets in")
				require.NoError(rt, w.store.Access.SetRole(context.Background(), "project", w.projects[2*i], lets, permissions.SetOf(permissions.ProjectsOpen), permissions.Set{}))
			}
		}
		for range rapid.IntRange(2, 12).Draw(rt, "before") {
			w.change(rt)
		}
		for range rapid.IntRange(1, 3).Draw(rt, "rounds") {
			want := w.answers(access.WithMemo(caller, w.oneByOne.accessSvc.NewMemo()), w.oneByOne, actions)
			require.Equal(rt, want, w.answers(access.WithMemo(caller, w.svc.accessSvc.NewMemo()), w.svc, actions), "a new request")
			require.Equal(rt, want, w.answers(kept, w.svc, actions), "a memo that lived through the writes")
			w.sameRoles(rt)
			// The next write lands in the middle of a read into the kept memo, so what was read before it must not stay.
			w.change(rt)
			w.meanwhile = func() { w.change(rt) }
			w.answers(kept, w.svc, actions)
			w.meanwhile = nil
		}
	})
}

// sameRoles holds workspace_list's roles to what each workspace says on its own.
func (w *manyWorkspaces) sameRoles(t *rapid.T) {
	ctx := context.Background()
	got, err := w.svc.tenancySvc.RolesEverywhere(ctx, uMany)
	require.NoError(t, err)
	in, err := w.svc.tenancySvc.ListForUser(ctx, uMany)
	require.NoError(t, err)
	require.Len(t, got, len(in))
	for _, ws := range in {
		want, err := w.svc.tenancySvc.MemberRoles(ctx, ws.ID, uMany)
		require.NoError(t, err)
		require.Equal(t, want, got[ws.ID])
	}
}

// TestStatements_ReadsOverEveryWorkspaceCostTheSameForAnyNumber: what someone may list across their workspaces, each
// with a project whose rules let their role in, costs the same in two workspaces and in forty.
func TestStatements_ReadsOverEveryWorkspaceCostTheSameForAnyNumber(t *testing.T) {
	t.Parallel()
	paths := map[string]func(ctx context.Context, f permFixture) (int, error){
		"the projects they are in": func(ctx context.Context, f permFixture) (int, error) {
			projects, _, err := f.svc.accessSvc.CallerProjects(ctx, permissions.TicketsRead)
			return len(projects), err
		},
		"the stacks they reach": func(ctx context.Context, f permFixture) (int, error) {
			reach, _, err := f.svc.accessSvc.CallerStacks(ctx, "", permissions.StacksRead)
			return len(reach.ProjectIDs), err
		},
		"their roles by name": func(ctx context.Context, f permFixture) (int, error) {
			held, err := f.svc.tenancySvc.RolesEverywhere(ctx, uPlain)
			return len(held), err
		},
	}
	for name, read := range paths {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cost := func(n int) (statements int64, found int) {
				f, st, _ := newCountedFixtureDB(t)
				ctx, now := t.Context(), time.Now()
				for i := range n {
					ws, role, project := fmt.Sprintf("ws-%d", i), fmt.Sprintf("role-ws-%d", i), fmt.Sprintf("p-ws-%d", i)
					require.NoError(t, f.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: ws, Name: ws, Slug: ws, CreatedAt: now, UpdatedAt: now}))
					require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: role, WorkspaceID: ws, Name: "Dev", Permissions: permissions.SetOf(permissions.TicketsRead, permissions.StacksRead), CreatedAt: now, UpdatedAt: now}))
					require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: uPlain, WorkspaceID: ws, RoleID: role, CreatedAt: now}))
					require.NoError(t, f.store.Projects.Create(ctx, &workspace.Project{ID: project, Name: project, Prefix: fmt.Sprintf("W%d", i), WorkspaceID: ws, CreatedAt: now, UpdatedAt: now}))
					require.NoError(t, f.store.Access.SetRole(ctx, "project", project, role, permissions.SetOf(permissions.ProjectsOpen), permissions.Set{}))
				}
				asker := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uPlain}), f.svc.accessSvc.NewMemo())
				st.Reset()
				found, err := read(asker, f)
				require.NoError(t, err)
				return st.Count(), found
			}
			few, inTwo := cost(2)
			many, inForty := cost(40)
			assert.Equal(t, few, many)
			assert.Equal(t, 38, inForty-inTwo, "each workspace adds what it holds")
		})
	}
}
