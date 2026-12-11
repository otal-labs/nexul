package main

import (
	"context"
	"slices"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
)

// The cast's accounts. Alice and Bob write, Carol reads, Mallory is no member; Bob is denied the restricted folder.
const (
	simOwner   = "sim-owner"
	simAlice   = "sim-alice"
	simBob     = "sim-bob"
	simCarol   = "sim-carol"
	simMallory = "sim-mallory"

	simRoleOwner  = "sim-role-owner"
	simRoleWriter = "sim-role-writer"
	simRoleReader = "sim-role-reader"
)

// simActor is one way a call comes in: whose it is and on what credential.
type simActor struct {
	name  string
	actor identity.Actor
	// wrap adds what the adapter the credential comes through adds, such as the MCP mark.
	wrap func(context.Context) context.Context
}

// person reports a member on their own signed-in device: the only caller whose act counts as a person's decision.
func (a simActor) person() bool { return a.actor.OnOwnDevice() && a.wrap == nil }

func simCast() []simActor {
	overMCP := tickets.WithViaMCP
	return []simActor{
		{name: "owner", actor: identity.Actor{ID: simOwner, Session: true}},
		{name: "alice", actor: identity.Actor{ID: simAlice, Session: true}},
		{name: "bob (folder deny)", actor: identity.Actor{ID: simBob, Session: true}},
		{name: "carol (reader)", actor: identity.Actor{ID: simCarol, Session: true}},
		{name: "alice's personal token over MCP", actor: identity.Actor{ID: simAlice, MCP: true}, wrap: overMCP},
		{name: "bob's token held to the general project", actor: identity.Actor{ID: simBob, Projects: []string{pGeneral}}},
		{name: "alice's automation", actor: identity.Actor{ID: simAlice, Scopes: []string{"tickets:read", "tickets:write", "docs:read", "docs:write"},
			Automation: &identity.AutomationRef{ID: "sim-automation", Name: "Nightly", WorkspaceID: wsDefault}}},
		{name: "alice's narrowed play run", actor: identity.Actor{ID: simAlice, MCP: true, Toolset: string(mcptool.ToolsetTicketsDocs)}, wrap: overMCP},
		{name: "bob's session bearer over MCP", actor: identity.Actor{ID: simBob, Session: true, MCP: true}, wrap: overMCP},
		{name: "mallory (no member)", actor: identity.Actor{ID: simMallory, Session: true}},
	}
}

// simModel is what must be true: who holds what, and the state of each thing the cast made.
type simModel struct {
	roles   map[string]permissions.Set
	owners  map[string]bool
	members map[string][]string
	// rules are the allow and deny rules on an entity ("project:id", "folder:id", "doc:id"), by target ("role:id", "user:id").
	rules   map[string]map[string]*simRule
	tickets []*simTicket
	// requests are the feedback board requests strangers posted; strangerTexts counts the hostile texts sent so far.
	requests      []*string
	strangerTexts int
	folders       []*simFolder
	docs          []*simDoc
	// words counts the words written into docs and memories, one per write.
	words int
	// memoryReview is the project's memory review switch; publishedWords is every word a published copy ever held.
	memories       []*simMemory
	memoryReview   bool
	publishedWords map[string]bool
}

type simRule struct{ allow, deny permissions.Set }

func (r *simRule) state(a permissions.Action) (set, allowed bool) {
	if r == nil {
		return false, false
	}
	if r.deny.Has(a) {
		return true, false
	}
	return r.allow.Has(a), true
}

// apply is one entity's rules on allowed: a role rule that allows wins over one that denies, and the person's own rule
// wins over both.
func (m *simModel) apply(allowed bool, entity, user string, action permissions.Action) bool {
	rules := m.rules[entity]
	denied, granted := false, false
	for _, role := range m.members[user] {
		set, ok := rules["role:"+role].state(action)
		granted = granted || (set && ok)
		denied = denied || (set && !ok)
	}
	if granted {
		allowed = true
	}
	if denied && !granted {
		allowed = false
	}
	if set, ok := rules["user:"+user].state(action); set {
		allowed = ok
	}
	return allowed
}

// in reports whether user is in project: the Owner always, a member by a rule that allows In this project.
func (m *simModel) in(user, project string) bool {
	if m.owner(user) {
		return true
	}
	return len(m.members[user]) > 0 && m.apply(false, "project:"+project, user, permissions.ProjectsOpen)
}

func (m *simModel) owner(user string) bool {
	return slices.ContainsFunc(m.members[user], func(role string) bool { return m.owners[role] })
}

// can is the model's answer for action on what sits in project under the entities in chain, outermost first.
func (m *simModel) can(a simActor, action permissions.Action, project string, chain ...string) bool {
	user := a.actor.ID
	if len(a.actor.Projects) > 0 && !slices.Contains(a.actor.Projects, project) {
		return false
	}
	if m.owner(user) {
		return true
	}
	if !m.in(user, project) {
		return false
	}
	allowed := false
	for _, role := range m.members[user] {
		allowed = allowed || m.roles[role].Has(action)
	}
	for _, entity := range append([]string{"project:" + project}, chain...) {
		allowed = m.apply(allowed, entity, user, action)
	}
	return allowed
}

func (m *simModel) rule(entity, target string) *simRule {
	if m.rules[entity] == nil {
		m.rules[entity] = map[string]*simRule{}
	}
	if m.rules[entity][target] == nil {
		m.rules[entity][target] = &simRule{}
	}
	return m.rules[entity][target]
}

// seedCast writes the cast's accounts, roles and memberships, and the model's copy of them.
func (w *simWorld) seedCast() {
	t, ctx := w.t, w.ctx
	w.actors = simCast()
	now := time.Now()
	for _, id := range []string{simOwner, simAlice, simBob, simCarol, simMallory} {
		_, _, err := w.store.Users.UpsertUser(ctx, &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: id})
		require.NoError(t, err)
	}
	writer := permissions.SetOf(permissions.TicketsRead, permissions.TicketsWrite, permissions.TicketsDelete, permissions.DocsRead, permissions.DocsWrite, permissions.DocsDelete,
		permissions.DocsThread, permissions.MemoriesRead, permissions.MemoriesWrite, permissions.PlaysRead, permissions.PlaysRun, permissions.ChatWrite,
		permissions.ChannelsRead, permissions.ChannelsPost)
	reader := permissions.SetOf(permissions.TicketsRead, permissions.DocsRead, permissions.MemoriesRead, permissions.PlaysRead, permissions.ChannelsRead, permissions.ChannelsPost)
	w.m.roles = map[string]permissions.Set{simRoleWriter: writer, simRoleReader: reader}
	w.m.owners = map[string]bool{simRoleOwner: true}
	w.m.members = map[string][]string{simOwner: {simRoleOwner}, simAlice: {simRoleWriter}, simBob: {simRoleWriter}, simCarol: {simRoleReader}}
	w.m.rules = map[string]map[string]*simRule{}
	w.m.publishedWords = map[string]bool{}
	for _, r := range []*roles.Role{
		{ID: simRoleOwner, WorkspaceID: wsDefault, Name: "Owner", IsOwnerRole: true},
		{ID: simRoleWriter, WorkspaceID: wsDefault, Name: "Writer", Permissions: writer},
		{ID: simRoleReader, WorkspaceID: wsDefault, Name: "Reader", Permissions: reader},
	} {
		r.CreatedAt, r.UpdatedAt = now, now
		require.NoError(t, w.store.Roles.Create(ctx, r))
	}
	for user, held := range w.m.members {
		require.NoError(t, w.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: wsDefault, RoleID: held[0], CreatedAt: now}))
	}
	for _, role := range []string{simRoleWriter, simRoleReader} {
		_, err := w.db.Exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, allow, deny, created_at, updated_at)
VALUES ('project', ?, 'role', ?, '["projects:open"]', '[]', 1, 1)`, pGeneral, role)
		require.NoError(t, err)
		w.m.rule("project:"+pGeneral, "role:"+role).allow = permissions.SetOf(permissions.ProjectsOpen)
	}
}
