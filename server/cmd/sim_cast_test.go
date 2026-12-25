package main

import (
	"context"
	"encoding/json"
	"fmt"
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

// given is whether the caller's credential was given action, which only a scoped token's scopes say no to (ADR 0599).
func (a simActor) given(action permissions.Action) bool {
	return a.actor.Scopes == nil || action == permissions.Member || slices.Contains(a.actor.Scopes, string(action))
}

// castOf is every way the people call: each in their browser, then the first writer's and the second's tokens and
// agents, and last someone who is no member. owner, writer and other are account ids; others join as browsers only.
func (w *simWorld) castOf(owner, writer, other, outsider string, more ...string) []simActor {
	overMCP := tickets.WithViaMCP
	cast := []simActor{
		{name: "person 1 (owner)", actor: identity.Actor{ID: owner, Session: true}},
		{name: "person 2", actor: identity.Actor{ID: writer, Session: true}},
		{name: "person 3", actor: identity.Actor{ID: other, Session: true}},
	}
	for i, id := range more {
		cast = append(cast, simActor{name: fmt.Sprintf("person %d", 4+i), actor: identity.Actor{ID: id, Session: true}})
	}
	return append(cast,
		simActor{name: "person 2's personal token over MCP", actor: identity.Actor{ID: writer, MCP: true}, wrap: overMCP},
		simActor{name: "person 3's token held to the project", actor: identity.Actor{ID: other, Projects: []string{w.project}}},
		simActor{name: "person 2's automation", actor: identity.Actor{ID: writer, Scopes: []string{"tickets:read", "tickets:write", "docs:read", "docs:write"},
			Automation: &identity.AutomationRef{ID: "sim-automation", Name: "Nightly", WorkspaceID: w.workspace}}},
		simActor{name: "person 2's narrowed play run", actor: identity.Actor{ID: writer, MCP: true, Toolset: string(mcptool.ToolsetTicketsDocs)}, wrap: overMCP},
		simActor{name: "person 3's session bearer over MCP", actor: identity.Actor{ID: other, Session: true, MCP: true}, wrap: overMCP},
		simActor{name: "no member", actor: identity.Actor{ID: outsider, Session: true}},
	)
}

// simModel is what must be true: who holds what, and the state of each thing the cast made.
type simModel struct {
	roles   map[string]permissions.Set
	owners  map[string]bool
	members map[string][]string
	// joined are the workspace's members, whatever roles they hold; logins names each account as tickets name people.
	joined []string
	logins map[string]string
	// rules are the allow and deny rules on an entity ("project:id", "folder:id", "doc:id"), by target ("role:id", "user:id").
	rules   map[string]map[string]*simRule
	tickets []*simTicket
	// tested is the ticket whose test results changed last.
	tested *simTicket
	// asks are the questions the cast's agents asked each other.
	asks []*simAsk
	// monthly and breaker are the workspace's run caps, 0 for off; started are the automatic runs the queue started,
	// tripped the breakers that stood tripped after the last step, and settled says the starting data was taken in.
	monthly, breaker int
	started          []simStart
	seen             map[string]bool
	tripped          map[string]bool
	settled          bool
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
	// wordBy is who saved each memory word.
	wordBy map[string]string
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
	return slices.Contains(m.joined, user) && m.apply(false, "project:"+project, user, permissions.ProjectsOpen)
}

func (m *simModel) owner(user string) bool {
	return slices.ContainsFunc(m.members[user], func(role string) bool { return m.owners[role] })
}

// can is the model's answer for action on what sits in project under the entities in chain, outermost first.
func (m *simModel) can(a simActor, action permissions.Action, project string, chain ...string) bool {
	user := a.actor.ID
	if len(a.actor.Projects) > 0 && !slices.Contains(a.actor.Projects, project) || !a.given(action) {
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

// seedCast writes the cast's accounts, roles and memberships into an empty database: an Owner, two writers of whom
// the second is denied a folder later, a reader, and someone who is no member.
func (w *simWorld) seedCast() {
	t, ctx := w.t, w.ctx
	w.workspace, w.project = wsDefault, pGeneral
	now := time.Now()
	for _, id := range []string{simOwner, simAlice, simBob, simCarol, simMallory} {
		_, _, err := w.store.Users.UpsertUser(ctx, &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: id})
		require.NoError(t, err)
	}
	writer := permissions.SetOf(permissions.TicketsRead, permissions.TicketsWrite, permissions.TicketsDelete, permissions.DocsRead, permissions.DocsWrite, permissions.DocsDelete,
		permissions.DocsThread, permissions.MemoriesRead, permissions.MemoriesWrite, permissions.PlaysRead, permissions.PlaysRun, permissions.ChatWrite,
		permissions.ChannelsRead, permissions.ChannelsPost)
	reader := permissions.SetOf(permissions.TicketsRead, permissions.DocsRead, permissions.MemoriesRead, permissions.PlaysRead, permissions.ChannelsRead, permissions.ChannelsPost)
	for _, r := range []*roles.Role{
		{ID: simRoleOwner, WorkspaceID: wsDefault, Name: "Owner", IsOwnerRole: true},
		{ID: simRoleWriter, WorkspaceID: wsDefault, Name: "Writer", Permissions: writer},
		{ID: simRoleReader, WorkspaceID: wsDefault, Name: "Reader", Permissions: reader},
	} {
		r.CreatedAt, r.UpdatedAt = now, now
		require.NoError(t, w.store.Roles.Create(ctx, r))
	}
	for user, role := range map[string]string{simOwner: simRoleOwner, simAlice: simRoleWriter, simBob: simRoleWriter, simCarol: simRoleReader} {
		require.NoError(t, w.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: wsDefault, RoleID: role, CreatedAt: now}))
	}
	for _, role := range []string{simRoleWriter, simRoleReader} {
		_, err := w.db.Exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, allow, deny, created_at, updated_at)
VALUES ('project', ?, 'role', ?, '["projects:open"]', '[]', 1, 1)`, pGeneral, role)
		require.NoError(t, err)
	}
	w.actors = w.castOf(simOwner, simAlice, simBob, simMallory, simCarol)
}

// adoptCast takes the cast from the database the run starts on (-sim.db): its largest workspace, that workspace's
// busiest project, an Owner, the members with the most and the fewest rights in the project, and someone outside the
// workspace. The simulation never prints who they are.
func (w *simWorld) adoptCast() {
	t := w.t
	one := func(query string, args ...any) string {
		var out string
		require.NoError(t, w.db.QueryRow(query, args...).Scan(&out), query)
		return out
	}
	w.workspace = one(`SELECT workspace_id FROM workspace_members GROUP BY workspace_id ORDER BY COUNT(*) DESC, workspace_id LIMIT 1`)
	w.project = one(`SELECT p.id FROM projects p WHERE p.workspace_id = ? ORDER BY (SELECT COUNT(*) FROM permission_overwrites o WHERE o.resource_type = 'project' AND o.resource_id = p.id) DESC,
		(SELECT COUNT(*) FROM tickets t WHERE t.project_id = p.id) DESC, p.id LIMIT 1`, w.workspace)
	owner := one(`SELECT mr.user_id FROM member_roles mr JOIN roles r ON r.id = mr.role_id WHERE mr.workspace_id = ? AND r.is_owner_role = 1 ORDER BY mr.created_at, mr.user_id LIMIT 1`, w.workspace)
	rows, err := w.db.Query(`SELECT user_id FROM workspace_members WHERE workspace_id = ? AND user_id != ? ORDER BY created_at, user_id`, w.workspace, owner)
	require.NoError(t, err)
	var members []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		members = append(members, id)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.GreaterOrEqual(t, len(members), 2, "the workspace needs two members beside its Owner")
	outsider := one(`SELECT id FROM users WHERE id NOT IN (SELECT user_id FROM workspace_members WHERE workspace_id = ?) ORDER BY created_at, id LIMIT 1`, w.workspace)
	w.loadModel()
	// The writer is who holds the most of what the steps do in the project; the other is who holds the least.
	held := func(user string) int {
		n := 0
		for _, action := range []permissions.Action{permissions.TicketsRead, permissions.TicketsWrite, permissions.DocsRead, permissions.DocsWrite, permissions.MemoriesWrite, permissions.PlaysRun} {
			if w.m.can(simActor{actor: identity.Actor{ID: user}}, action, w.project) {
				n++
			}
		}
		return n
	}
	slices.SortStableFunc(members, func(a, b string) int { return held(b) - held(a) })
	w.actors = w.castOf(owner, members[0], members[len(members)-1], outsider, members[1:len(members)-1]...)
}

// loadModel reads who holds what from the store: the roles, who holds them, and every rule on a project, a folder or
// a doc. From here the model follows the steps on its own.
func (w *simWorld) loadModel() {
	t := w.t
	w.m.roles, w.m.owners, w.m.members = map[string]permissions.Set{}, map[string]bool{}, map[string][]string{}
	w.m.rules, w.m.publishedWords, w.m.wordBy = map[string]map[string]*simRule{}, map[string]bool{}, map[string]string{}
	set := func(raw string) permissions.Set {
		var names []string
		require.NoError(t, json.Unmarshal([]byte(raw), &names))
		return permissions.SetOfStrings(names)
	}
	rows, err := w.db.Query(`SELECT id, permissions, is_owner_role FROM roles WHERE workspace_id = ?`, w.workspace)
	require.NoError(t, err)
	for rows.Next() {
		var id, perms string
		var owner bool
		require.NoError(t, rows.Scan(&id, &perms, &owner))
		w.m.roles[id], w.m.owners[id] = set(perms), owner
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	rows, err = w.db.Query(`SELECT user_id, role_id FROM member_roles WHERE workspace_id = ? ORDER BY created_at, role_id`, w.workspace)
	require.NoError(t, err)
	for rows.Next() {
		var user, role string
		require.NoError(t, rows.Scan(&user, &role))
		w.m.members[user] = append(w.m.members[user], role)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	rows, err = w.db.Query(`SELECT user_id FROM workspace_members WHERE workspace_id = ?`, w.workspace)
	require.NoError(t, err)
	for rows.Next() {
		var user string
		require.NoError(t, rows.Scan(&user))
		w.m.joined = append(w.m.joined, user)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	w.m.logins = map[string]string{}
	rows, err = w.db.Query(`SELECT id, login FROM users`)
	require.NoError(t, err)
	for rows.Next() {
		var id, login string
		require.NoError(t, rows.Scan(&id, &login))
		w.m.logins[id] = login
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	rows, err = w.db.Query(`SELECT resource_type, resource_id, target, COALESCE(user_id, role_id), allow, deny FROM permission_overwrites WHERE resource_type IN ('project', 'folder', 'doc')`)
	require.NoError(t, err)
	for rows.Next() {
		var kind, id, target, who, allow, deny string
		require.NoError(t, rows.Scan(&kind, &id, &target, &who, &allow, &deny))
		if target == "person" {
			target = "user"
		}
		rule := w.m.rule(kind+":"+id, target+":"+who)
		rule.allow, rule.deny = set(allow), set(deny)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.NoError(t, w.db.QueryRow(`SELECT COUNT(*) FROM memory_review_projects WHERE project_id = ?`, w.project).Scan(&w.m.memoryReview))
	w.m.seen, w.m.tripped = map[string]bool{}, map[string]bool{}
	caps, err := w.store.PlayQueue.RunCaps(w.ctx, w.workspace)
	require.NoError(t, err)
	w.m.monthly, w.m.breaker = caps.MonthlyRuns, caps.BreakerRuns
}
