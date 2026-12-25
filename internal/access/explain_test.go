package access

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// fakeNames resolves the explain fixture's names and counts how often it is asked.
type fakeNames struct {
	mu    sync.Mutex
	calls int
}

var explainNames = map[string]string{
	"workspace/ws": "Acme", "project/p-store": "Storefront", "project/p-back": "Backoffice", "doc/d-price": "Pricing",
	"play/play-notes": "Release notes", "role/role-owner": "Owner", "role/role-dev": "Developer", "role/role-plain": "Member",
	"role/role-client": "Client", "person/alice": "alice", "person/bob": "bob", "person/sam": "sam", "person/lena": "lena",
	"person/outsider": "outsider", "person/nina": "nina", "role/role-front": "Frontend", "folder/f-sales": "Sales",
	"channel/c-announce": "#announce", "channel/c-secret": "#secret", "role/role-member": "Member", "role/role-viewer": "Viewer",
	"role/role-lead": "Lead", "person/wanda": "wanda", "person/vera": "vera",
}

func (f *fakeNames) Name(_ context.Context, entityType, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	name, ok := explainNames[entityType+"/"+id]
	if !ok {
		return "", apperrs.ErrNotFound
	}
	return name, nil
}

func (f *fakeNames) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// explainFixture is workspace Acme: alice its Owner, bob a Developer with a workspace deny of tickets:read and a deny
// on doc Pricing and play Release notes, sam a Member with a workspace allow of tickets:write and Pricing shared, lena
// a Client listed in Storefront by name with tickets:write there, and nina with no role. Developers are in both
// projects, sam in Storefront by name.
func explainFixture(t *testing.T) (*Service, *fakeNames) {
	t.Helper()
	repo := newFakeRepo()
	roles := newFakeRoles()
	roles.set("ws", "alice", RoleInfo{RoleID: "role-owner", IsOwnerRole: true})
	roles.set("ws", "bob", RoleInfo{RoleID: "role-dev", Permissions: permissions.SetOf(permissions.DocsRead, permissions.DocsWrite,
		permissions.TicketsRead, permissions.PlaysRead, permissions.PlaysRun)})
	roles.set("ws", "sam", RoleInfo{RoleID: "role-plain"})
	roles.set("ws", "lena", RoleInfo{RoleID: "role-client", Permissions: permissions.SetOf(permissions.TicketsRead,
		permissions.DocsRead, permissions.TopologyRead)})
	roles.set("ws", "nina", RolesHeld())
	s := newService(repo, newFakeUsers())
	s.SetRoles(roles)
	s.SetScopes(fakeScopes{projects: map[string]string{"p-store": "ws", "p-back": "ws"}})
	s.SetDocWorkspaces(&fakeDocWorkspace{byDoc: map[string]string{"d-price": "ws", "d-plan": "ws"}, projectOf: map[string]string{"d-price": "p-store", "d-plan": "p-store"}})
	s.SetPlayWorkspaces(&fakePlayWorkspace{byPlay: map[string]string{"play-notes": "ws"}})
	names := &fakeNames{}
	s.SetNames(names)
	ctx := context.Background()
	open := permissions.SetOf(permissions.ProjectsOpen)
	require.NoError(t, repo.SetRole(ctx, resourceTypeProject, "p-store", "role-dev", open, nil))
	require.NoError(t, repo.SetRole(ctx, resourceTypeProject, "p-back", "role-dev", open, nil))
	require.NoError(t, repo.Set(ctx, resourceTypeProject, "p-store", "sam", open, nil))
	require.NoError(t, repo.Set(ctx, resourceTypeProject, "p-store", "lena", permissions.SetOf(permissions.ProjectsOpen, permissions.TicketsWrite), nil))
	require.NoError(t, repo.Set(ctx, resourceTypeWorkspace, "ws", "sam", permissions.SetOf(permissions.TicketsWrite), nil))
	require.NoError(t, repo.Set(ctx, resourceTypeWorkspace, "ws", "bob", nil, permissions.SetOf(permissions.TicketsRead)))
	require.NoError(t, repo.Set(ctx, resourceTypeDoc, "d-price", "sam", permissions.SetOf(permissions.DocsRead), nil))
	require.NoError(t, repo.Set(ctx, resourceTypeDoc, "d-price", "bob", nil, permissions.SetOf(permissions.DocsWrite)))
	require.NoError(t, repo.Set(ctx, resourceTypePlay, "play-notes", "bob", nil, permissions.SetOf(permissions.PlaysRun)))
	return s, names
}

func src(kind, entityType, entityID, targetType, targetID, state string) Source {
	return Source{Kind: kind, EntityType: entityType, EntityID: entityID, TargetType: targetType, TargetID: targetID, State: state}
}

func TestDecide_Source(t *testing.T) {
	s, _ := explainFixture(t)
	tests := []struct {
		name                   string
		user, project          string
		action                 permissions.Action
		resourceType, resource string
		held                   bool
		source                 Source
		sentence               string
	}{
		{"owner", "alice", "p-store", permissions.DocsWrite, resourceTypeDoc, "d-price", true,
			src(SourceOwner, "workspace", "ws", TargetRole, "role-owner", StateAllow), "Owner of Acme"},
		{"role", "bob", "p-store", permissions.DocsRead, "", "", true,
			src(SourceRole, "workspace", "ws", TargetRole, "role-dev", StateAllow), "Allowed by role Developer"},
		{"role missing", "bob", "p-store", permissions.StacksWrite, "", "", false,
			src(SourceRole, "workspace", "ws", TargetRole, "role-dev", StateDeny), "Not allowed: role Developer doesn't grant it"},
		{"a rule left on the workspace allows nothing", "sam", "p-store", permissions.TicketsWrite, "", "", false,
			src(SourceRole, "workspace", "ws", TargetRole, "role-plain", StateDeny), "Not allowed: role Member doesn't grant it"},
		{"a rule left on the workspace denies nothing", "bob", "p-store", permissions.TicketsRead, "", "", true,
			src(SourceRole, "workspace", "ws", TargetRole, "role-dev", StateAllow), "Allowed by role Developer"},
		{"in a project, the role answers", "lena", "p-store", permissions.TicketsRead, "", "", true,
			src(SourceRole, "workspace", "ws", TargetRole, "role-client", StateAllow), "Allowed by role Client"},
		{"in a project, its rule for the person", "lena", "p-store", permissions.TicketsWrite, "", "", true,
			src(SourceRule, "project", "p-store", TargetPerson, "lena", StateAllow), "Allowed on project Storefront for lena"},
		{"a project nothing lists them in", "lena", "p-back", permissions.TicketsRead, "", "", false,
			src(SourceNotInProject, "project", "p-back", TargetPerson, "lena", StateDeny), "Not found: lena isn't in project Backoffice"},
		{"a project action with no project named", "lena", "", permissions.TicketsRead, "", "", false,
			src(SourceOutsideProject, "workspace", "ws", TargetPerson, "lena", StateDeny), "Not allowed: it counts only inside a project"},
		{"an instance action from the role", "lena", "", permissions.TopologyRead, "", "", true,
			src(SourceRole, "workspace", "ws", TargetRole, "role-client", StateAllow), "Allowed by role Client"},
		{"no role", "nina", "", permissions.ChatWrite, "", "", false,
			src(SourceRole, "workspace", "ws", TargetPerson, "nina", StateDeny), "Not allowed: nina holds no role"},
		{"doc allow", "sam", "p-store", permissions.DocsRead, resourceTypeDoc, "d-price", true,
			src(SourceRule, "doc", "d-price", TargetPerson, "sam", StateAllow), "Allowed on doc Pricing for sam"},
		{"doc deny", "bob", "p-store", permissions.DocsWrite, resourceTypeDoc, "d-price", false,
			src(SourceRule, "doc", "d-price", TargetPerson, "bob", StateDeny), "Denied on doc Pricing for bob"},
		{"play deny", "bob", "", permissions.PlaysRun, resourceTypePlay, "play-notes", false,
			src(SourceRule, "play", "play-notes", TargetPerson, "bob", StateDeny), "Denied on play Release notes for bob"},
		{"not a member", "outsider", "", permissions.TicketsRead, "", "", false,
			src(SourceMember, "workspace", "ws", TargetPerson, "outsider", StateDeny), "Not found: outsider isn't a member of Acme"},
		{"a member opening the workspace", "sam", "", permissions.Member, "", "", true,
			src(SourceMember, "workspace", "ws", TargetPerson, "sam", StateAllow), "Member of Acme"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			held, got := s.check(ctx, tt.user, "ws", tt.project, tt.action, tt.resourceType, tt.resource)
			assert.Equal(t, tt.held, held)
			assert.Equal(t, tt.source, got)
			assert.Equal(t, tt.sentence, s.namer(ctx).named(got).Sentence)
		})
	}
	t.Run("Decide asks the same check by the entity alone", func(t *testing.T) {
		held, got, err := s.Decide(context.Background(), "bob", resourceTypeDoc, "d-price", permissions.DocsWrite)
		require.NoError(t, err)
		assert.False(t, held)
		assert.Equal(t, src(SourceRule, "doc", "d-price", TargetPerson, "bob", StateDeny), got)
	})
}

// roleRule is a rule on target's role or person: allow and deny name the action, "" is Fallback.
func roleRule(entityType, entityID, target, id, state string, action permissions.Action) *Overwrite {
	ow := &Overwrite{ResourceType: entityType, ResourceID: entityID, Target: target}
	if target == TargetRole {
		ow.RoleID = id
	}
	if target == TargetPerson {
		ow.UserID = id
	}
	if state == StateAllow {
		ow.Allow = permissions.SetOf(action)
	}
	if state == StateDeny {
		ow.Deny = permissions.SetOf(action)
	}
	return ow
}

// TestDecide_RoleRules: between the rules for the roles held Allow wins, the rule naming the person beats them, and the
// nearer entity beats the farther one, each answer naming the rule that set it.
func TestDecide_RoleRules(t *testing.T) {
	const action = permissions.DocsWrite
	doc := func(target, id, state string) *Overwrite {
		return roleRule("doc", "d-price", target, id, state, action)
	}
	onDoc := func(target, id, state string) Source { return src(SourceRule, "doc", "d-price", target, id, state) }
	notHeld := src(SourceRole, "workspace", "ws", TargetRole, "role-dev", StateDeny)
	held := src(SourceRole, "workspace", "ws", TargetRole, "role-dev", StateAllow)
	tests := []struct {
		name       string
		base       bool
		dev, front string
		person     string
		allowed    bool
		source     Source
	}{
		{name: "allow, allow", dev: StateAllow, front: StateAllow, allowed: true, source: onDoc(TargetRole, "role-dev", StateAllow)},
		{name: "allow, fallback", dev: StateAllow, allowed: true, source: onDoc(TargetRole, "role-dev", StateAllow)},
		{name: "allow, deny", dev: StateAllow, front: StateDeny, allowed: true, source: onDoc(TargetRole, "role-dev", StateAllow)},
		{name: "fallback, allow", front: StateAllow, allowed: true, source: onDoc(TargetRole, "role-front", StateAllow)},
		{name: "fallback, fallback", source: notHeld},
		{name: "fallback, fallback over a role that grants it", base: true, allowed: true, source: held},
		{name: "fallback, deny", base: true, front: StateDeny, source: onDoc(TargetRole, "role-front", StateDeny)},
		{name: "deny, allow", dev: StateDeny, front: StateAllow, allowed: true, source: onDoc(TargetRole, "role-front", StateAllow)},
		{name: "deny, fallback", base: true, dev: StateDeny, source: onDoc(TargetRole, "role-dev", StateDeny)},
		{name: "deny, deny", base: true, dev: StateDeny, front: StateDeny, source: onDoc(TargetRole, "role-dev", StateDeny)},
		{name: "the person denied over a role's allow", dev: StateAllow, person: StateDeny, source: onDoc(TargetPerson, "bob", StateDeny)},
		{name: "the person allowed over a role's deny", dev: StateDeny, front: StateDeny, person: StateAllow, allowed: true, source: onDoc(TargetPerson, "bob", StateAllow)},
		{name: "the person at fallback leaves the roles' answer", front: StateAllow, allowed: true, source: onDoc(TargetRole, "role-front", StateAllow)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dev := HeldRole{ID: "role-dev"}
			if tt.base {
				dev.Permissions = permissions.SetOf(action)
			}
			ws := workspaceLayers{userID: "bob", workspaceID: "ws", projectID: "p-store", listed: true, roles: RolesHeld(dev, HeldRole{ID: "role-front"}), member: true}
			rules := &Rules{Roles: []*Overwrite{doc(TargetRole, "role-dev", tt.dev), doc(TargetRole, "role-front", tt.front), doc(TargetRole, "role-client", StateDeny)}}
			if tt.person != "" {
				rules.Person = doc(TargetPerson, "bob", tt.person)
			}
			allowed, got := decide(ws, action, func() []*Rules { return []*Rules{rules} })
			assert.Equal(t, tt.allowed, allowed)
			assert.Equal(t, tt.source, got)
		})
	}
}

func TestSentence_NamesWhatItCan(t *testing.T) {
	s, _ := explainFixture(t)
	n := s.namer(context.Background())
	assert.Equal(t, "Allowed on doc Pricing for role Developer", n.named(src(SourceRule, "doc", "d-price", TargetRole, "role-dev", StateAllow)).Sentence)
	assert.Equal(t, "Denied on doc (unknown) for bob", n.named(src(SourceRule, "doc", "d-gone", TargetPerson, "bob", StateDeny)).Sentence, "a name it can't read is a placeholder, never its id")
	assert.Empty(t, n.named(Source{Kind: "unknown"}).Sentence)
	unnamed := newService(newFakeRepo(), newFakeUsers()).namer(context.Background())
	assert.Equal(t, "Allowed by role (unknown)", unnamed.named(src(SourceRole, "workspace", "ws", TargetRole, "role-dev", StateAllow)).Sentence, "unwired names are placeholders")
}

// TestRequire_ForbiddenNamesItsSourceOnlyWhenRead: a refusal reads no name until its message is, so a list dropping
// refused rows stays as cheap as before.
func TestRequire_ForbiddenNamesItsSourceOnlyWhenRead(t *testing.T) {
	s, names := explainFixture(t)
	bob := identity.WithActor(context.Background(), identity.Actor{ID: "bob"})

	err := s.RequireProject(bob, "p-store", permissions.StacksWrite)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Zero(t, names.count(), "no name read before the message")
	assert.Equal(t, "forbidden: stacks:write required (Not allowed: role Developer doesn't grant it)", err.Error())
	assert.Positive(t, names.count())

	err = s.RefuseDoc(bob, "bob", "d-price", permissions.DocsWrite)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Equal(t, "forbidden: docs:write required (Denied on doc Pricing for bob)", err.Error())

	outsider := identity.WithActor(context.Background(), identity.Actor{ID: "outsider"})
	err = s.Require(outsider, "ws", permissions.TicketsRead)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.NotContains(t, err.Error(), "member", "not found explains nothing")
}

func TestExplain(t *testing.T) {
	s, _ := explainFixture(t)
	ctx := context.Background()
	answer := func(t *testing.T, e *Explanation, action permissions.Action) Answer {
		t.Helper()
		for _, a := range e.Effective {
			if a.Action == action {
				return a
			}
		}
		t.Fatalf("no answer for %s", action)
		return Answer{}
	}

	t.Run("your own access on a doc you can open, with what its rule would leave", func(t *testing.T) {
		e, err := s.Explain(ctx, "sam", resourceTypeDoc, "d-price", "")
		require.NoError(t, err)
		assert.Equal(t, "sam", e.UserID)
		assert.Len(t, e.Effective, len(docActions))
		read := answer(t, e, permissions.DocsRead)
		assert.True(t, read.Allowed)
		assert.Equal(t, "Allowed on doc Pricing for sam", read.Source.Sentence)
		assert.Equal(t, "Pricing", read.Source.EntityName)
		assert.False(t, read.Fallback.Allowed)
		assert.Equal(t, "Not allowed: role Member doesn't grant it", read.Fallback.Source.Sentence)
	})
	t.Run("someone else's, with the manage permission", func(t *testing.T) {
		e, err := s.Explain(ctx, "alice", resourceTypeDoc, "d-price", "bob")
		require.NoError(t, err)
		write := answer(t, e, permissions.DocsWrite)
		assert.False(t, write.Allowed)
		assert.Equal(t, "Denied on doc Pricing for bob", write.Source.Sentence)
		assert.True(t, write.Fallback.Allowed)
		assert.Equal(t, "Allowed by role Developer", write.Fallback.Source.Sentence)
	})
	t.Run("someone else's without the manage permission is refused with its source", func(t *testing.T) {
		_, err := s.Explain(ctx, "bob", resourceTypeDoc, "d-plan", "sam")
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		assert.Equal(t, "forbidden: permissions:write required (Not allowed: role Developer doesn't grant it)", err.Error())
	})
	t.Run("a doc you can't read is not found", func(t *testing.T) {
		_, err := s.Explain(ctx, "sam", resourceTypeDoc, "d-plan", "")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		_, err = s.Explain(ctx, "outsider", resourceTypeDoc, "d-price", "alice")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("a play", func(t *testing.T) {
		e, err := s.Explain(ctx, "bob", resourceTypePlay, "play-notes", "")
		require.NoError(t, err)
		run := answer(t, e, permissions.PlaysRun)
		assert.Equal(t, "Denied on play Release notes for bob", run.Source.Sentence)
		assert.True(t, run.Fallback.Allowed)
	})
	t.Run("a project: the rule naming the person lets them in, and each row's Fallback leaves the rest of it", func(t *testing.T) {
		e, err := s.Explain(ctx, "alice", resourceTypeProject, "p-store", "lena")
		require.NoError(t, err)
		assert.Len(t, e.Effective, len(projectActions))
		read := answer(t, e, permissions.TicketsRead)
		assert.True(t, read.Allowed)
		assert.Equal(t, "Allowed by role Client", read.Fallback.Source.Sentence, "still in the project by the rest of the rule")
		write := answer(t, e, permissions.TicketsWrite)
		assert.Equal(t, "Allowed on project Storefront for lena", write.Source.Sentence)
		assert.Equal(t, "Not allowed: role Client doesn't grant it", write.Fallback.Source.Sentence)
		assert.Equal(t, "Not found: lena isn't in project Storefront", answer(t, e, permissions.ProjectsOpen).Fallback.Source.Sentence)

		_, err = s.Explain(ctx, "lena", resourceTypeProject, "p-back", "")
		require.ErrorIs(t, err, apperrs.ErrNotFound, "a project hidden from you")
		_, err = s.Explain(ctx, "bob", resourceTypeProject, "p-store", "lena")
		require.ErrorIs(t, err, apperrs.ErrForbidden, "another person's takes projects:access")
	})
	t.Run("what it can't explain", func(t *testing.T) {
		_, err := s.Explain(ctx, "", resourceTypeDoc, "d-price", "")
		require.ErrorIs(t, err, apperrs.ErrUnauthorized)
		_, err = s.Explain(ctx, "alice", "ticket", "t-1", "")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		_, err = s.Explain(ctx, "alice", resourceTypeProject, "p-gone", "")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		_, _, err = s.Decide(ctx, "alice", "ticket", "t-1", permissions.TicketsRead)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
}

// TestExplain_RunNamesTheSeeItNeeds: a play's Run answer keeps its own source and, while See isn't held, carries See's
// sentence as what it requires, for a person and for a role; with See held it requires nothing.
func TestExplain_RunNamesTheSeeItNeeds(t *testing.T) {
	s, _ := explainFixture(t)
	s.SetRoleWorkspaces(fakeRoleWorkspaces{"role-client": "ws"})
	ctx := context.Background()
	require.NoError(t, s.repo.Set(ctx, resourceTypePlay, "play-notes", "sam", permissions.SetOf(permissions.PlaysRun), permissions.SetOf(permissions.PlaysRead)))
	require.NoError(t, s.repo.(*fakeRepo).SetRole(ctx, resourceTypePlay, "play-notes", "role-client", permissions.SetOf(permissions.PlaysRun), permissions.SetOf(permissions.PlaysRead)))
	run := func(t *testing.T, e *Explanation) Answer {
		t.Helper()
		i := slices.IndexFunc(e.Effective, func(a Answer) bool { return a.Action == permissions.PlaysRun })
		require.GreaterOrEqual(t, i, 0)
		return e.Effective[i]
	}

	person, err := s.Explain(ctx, "alice", resourceTypePlay, "play-notes", "sam")
	require.NoError(t, err)
	got := run(t, person)
	assert.True(t, got.Allowed)
	assert.Equal(t, "Allowed on play Release notes for sam", got.Source.Sentence, "Run keeps its own source")
	assert.Equal(t, &Requirement{Action: permissions.PlaysRead, Sentence: "Denied on play Release notes for sam"}, got.Requires)

	role, err := s.ExplainRole(ctx, "alice", resourceTypePlay, "play-notes", "role-client")
	require.NoError(t, err)
	assert.Equal(t, &Requirement{Action: permissions.PlaysRead, Sentence: "Denied on play Release notes for role Client"}, run(t, role).Requires)

	seen, err := s.Explain(ctx, "alice", resourceTypePlay, "play-notes", "bob")
	require.NoError(t, err)
	assert.Nil(t, run(t, seen).Requires, "See held")
	for _, a := range person.Effective {
		if a.Action != permissions.PlaysRun {
			assert.Nil(t, a.Requires, "only Run waits on See")
		}
	}
}

var explainRoles = map[string]HeldRole{
	"role-owner":   {ID: "role-owner", IsOwner: true},
	"role-owner-b": {ID: "role-owner-b", IsOwner: true},
	"role-dev":     {ID: "role-dev", Permissions: permissions.SetOf(permissions.DocsRead, permissions.DocsWrite, permissions.TicketsRead)},
	"role-client":  {ID: "role-client", Permissions: permissions.SetOf(permissions.TicketsRead, permissions.DocsRead)},
	"role-member":  {ID: "role-member", Permissions: channelMember},
}

// TestExplainRole: a role's answers are a holder of it alone's, and its Fallback leaves out its own rule on the entity.
func TestExplainRole(t *testing.T) {
	s, _ := explainFixture(t)
	s.SetRoleWorkspaces(fakeRoleWorkspaces{"role-owner": "ws", "role-dev": "ws", "role-client": "ws", "role-elsewhere": "ws-2"})
	ctx := context.Background()
	require.NoError(t, s.repo.(*fakeRepo).SetRole(ctx, resourceTypeDoc, "d-price", "role-dev", nil, permissions.SetOf(permissions.DocsWrite)))
	answer := func(t *testing.T, e *Explanation, action permissions.Action) Answer {
		t.Helper()
		for _, a := range e.Effective {
			if a.Action == action {
				return a
			}
		}
		t.Fatalf("no answer for %s", action)
		return Answer{}
	}

	t.Run("on a project, a listed role without its rule is not listed", func(t *testing.T) {
		e, err := s.ExplainRole(ctx, "alice", resourceTypeProject, "p-store", "role-dev")
		require.NoError(t, err)
		assert.Equal(t, "role-dev", e.RoleID)
		open := answer(t, e, permissions.ProjectsOpen)
		assert.True(t, open.Allowed)
		assert.Equal(t, "Allowed on project Storefront for role Developer", open.Source.Sentence)
		assert.False(t, open.Fallback.Allowed)
		assert.Equal(t, "Not listed on project Storefront", open.Fallback.Source.Sentence)
		read := answer(t, e, permissions.TicketsRead)
		assert.Equal(t, "Allowed by role Developer", read.Source.Sentence)
		assert.Equal(t, "Allowed by role Developer", read.Fallback.Source.Sentence, "the rest of the role's rule keeps it in")
	})
	t.Run("on a doc, the role's project rule and grants answer under its own rule", func(t *testing.T) {
		e, err := s.ExplainRole(ctx, "alice", resourceTypeDoc, "d-price", "role-dev")
		require.NoError(t, err)
		write := answer(t, e, permissions.DocsWrite)
		assert.False(t, write.Allowed)
		assert.Equal(t, "Denied on doc Pricing for role Developer", write.Source.Sentence)
		assert.True(t, write.Fallback.Allowed)
		assert.Equal(t, "Allowed by role Developer", write.Fallback.Source.Sentence)
	})
	t.Run("on a doc, a role its project doesn't list", func(t *testing.T) {
		e, err := s.ExplainRole(ctx, "alice", resourceTypeDoc, "d-price", "role-client")
		require.NoError(t, err)
		assert.Equal(t, "Not listed on project Storefront", answer(t, e, permissions.DocsRead).Fallback.Source.Sentence)
	})
	t.Run("the Owner role", func(t *testing.T) {
		e, err := s.ExplainRole(ctx, "alice", resourceTypePlay, "play-notes", "role-owner")
		require.NoError(t, err)
		assert.Equal(t, "Owner of Acme", answer(t, e, permissions.PlaysRun).Fallback.Source.Sentence)
	})
	t.Run("what it refuses", func(t *testing.T) {
		_, err := s.ExplainRole(ctx, "", resourceTypeDoc, "d-price", "role-dev")
		require.ErrorIs(t, err, apperrs.ErrUnauthorized)
		_, err = s.ExplainRole(ctx, "bob", resourceTypeDoc, "d-price", "role-dev")
		require.ErrorIs(t, err, apperrs.ErrForbidden, "it takes managing the doc")
		_, err = s.ExplainRole(ctx, "sam", resourceTypeDoc, "d-plan", "role-dev")
		require.ErrorIs(t, err, apperrs.ErrNotFound, "a doc you can't read")
		_, err = s.ExplainRole(ctx, "alice", resourceTypeDoc, "d-price", "role-elsewhere")
		require.ErrorIs(t, err, apperrs.ErrNotFound, "another workspace's role")
		_, err = s.ExplainRole(ctx, "alice", "ticket", "t-1", "role-dev")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("over HTTP", func(t *testing.T) {
		rec := serveAccess(t, NewHandler(s).Routes(), identity.Actor{ID: "alice"}, http.MethodGet,
			"/api/permissions/explain?resource_type=project&resource_id=p-store&role_id=role-dev", "")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"role_id":"role-dev"`)
		rec = serveAccess(t, NewHandler(s).Routes(), identity.Actor{ID: "bob"}, http.MethodGet,
			"/api/permissions/explain?resource_type=project&resource_id=p-store&role_id=role-dev", "")
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})
}

func TestHandler_Explain(t *testing.T) {
	s, _ := explainFixture(t)
	h := NewHandler(s).Routes()

	rec := serveAccess(t, h, identity.Actor{ID: "alice"}, http.MethodGet, "/api/permissions/explain?resource_type=doc&resource_id=d-price&user_id=bob", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var e Explanation
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &e))
	assert.Equal(t, "bob", e.UserID)
	assert.NotEmpty(t, e.Effective[0].Source.Sentence)

	for path, want := range map[string]int{
		"/api/permissions/explain?resource_type=doc":                                    http.StatusBadRequest,
		"/api/permissions/explain?resource_type=doc&resource_id=d-plan&user_id=sam":     http.StatusForbidden,
		"/api/permissions/explain?resource_type=doc&resource_id=d-price&user_id=bob":    http.StatusOK,
		"/api/permissions/explain?resource_type=project&resource_id=p-back&user_id=sam": http.StatusForbidden,
	} {
		assert.Equal(t, want, serveAccess(t, h, identity.Actor{ID: "bob"}, http.MethodGet, path, "").Code, path)
	}
	assert.Contains(t, serveAccess(t, h, identity.Actor{ID: "bob"}, http.MethodGet, "/api/permissions/explain?resource_type=doc&resource_id=d-plan&user_id=sam", "").Body.String(),
		"Not allowed: role Developer doesn't grant it")
}

func TestGrantList_UserIDExplains(t *testing.T) {
	s, _ := explainFixture(t)

	got, err := callGrantTool(t, s, "alice", "permission_overwrite_list", `{"resource_type": "project", "resource_id": "p-store", "user_id": "lena"}`)
	require.NoError(t, err)
	assert.Equal(t, "lena", got.(*Explanation).UserID)

	_, err = callGrantTool(t, s, "bob", "permission_overwrite_list", `{"resource_type": "doc", "resource_id": "d-plan", "user_id": "sam"}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Contains(t, err.Error(), "Not allowed: role Developer doesn't grant it")
}

// A doc in the trash is there only for who may delete it: explained to a reader, it is as gone as its page says.
func TestExplain_ADocInTheTrash_IsNotFoundToItsReaders(t *testing.T) {
	s, repo := projectsFixture(t)
	s.SetDocWorkspaces(&fakeDocWorkspace{byDoc: map[string]string{"d-open": "ws"}, projectOf: map[string]string{"d-open": "p-open"}, trashed: map[string]bool{"d-open": true}})
	setOverwrite(repo, "doc", "d-open", "team", permissions.SetOf(permissions.PermissionsWrite))
	_, err := s.Explain(t.Context(), "team", "doc", "d-open", "")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.ExplainRole(t.Context(), "team", "doc", "d-open", "role-team")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.Explain(t.Context(), "owner", "doc", "d-open", "")
	require.NoError(t, err, "who may delete it finds it there")
}
