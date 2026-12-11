package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// The actions a step's rule sets on a project and on a folder or doc: the ones the other steps ask about.
var (
	simProjectActions = []permissions.Action{permissions.ProjectsOpen, permissions.TicketsRead, permissions.TicketsWrite, permissions.TicketsDelete, permissions.DocsRead,
		permissions.DocsWrite, permissions.DocsDelete, permissions.DocsThread, permissions.MemoriesRead, permissions.MemoriesWrite}
	simDocActions = []permissions.Action{permissions.DocsRead, permissions.DocsWrite, permissions.DocsDelete, permissions.DocsThread, permissions.PermissionsWrite}
	simStates     = []string{access.StateAllow, access.StateDeny, access.StateFallback}
)

// simEntity is what a rule sits on: its kind and id, the entities whose rules reach it, and the action that manages it.
type simEntity struct {
	kind, id string
	chain    []string
	manage   permissions.Action
	actions  []permissions.Action
}

// entity is the project, one of its folders or one of the docs, as the step's numbers pick.
func (w *simWorld) entity(op simOp) (simEntity, bool) {
	switch op.A % 3 {
	case 1:
		f := pick(w.m.folders, op.B)
		return simEntity{kind: "folder", id: f.id, chain: f.chain, manage: permissions.PermissionsWrite, actions: simDocActions}, true
	case 2:
		var live []*simDoc
		for _, d := range w.m.liveDocs() {
			if !d.trashed {
				live = append(live, d)
			}
		}
		d := pick(live, op.B)
		if d == nil {
			return simEntity{}, false
		}
		return simEntity{kind: "doc", id: d.id, chain: d.chain(), manage: permissions.PermissionsWrite, actions: simDocActions}, true
	}
	return simEntity{kind: "project", id: w.project, manage: permissions.ProjectsAccess, actions: simProjectActions}, true
}

// targets are who a rule can name: each person of the cast but the Owner, then each role of the workspace.
func (w *simWorld) targets() []string {
	var out []string
	for _, a := range w.actors[1:] {
		if id := "user:" + a.actor.ID; a.person() && slices.Contains(w.m.joined, a.actor.ID) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	var roles []string
	for id := range w.m.roles {
		if !w.m.owners[id] {
			roles = append(roles, "role:"+id)
		}
	}
	slices.Sort(roles)
	return append(out, roles...)
}

var simPermOps = []simOpDef{
	{kind: "perm.rule", weight: 4, run: func(w *simWorld, a simActor, op simOp) {
		e, ok := w.entity(op)
		targets := w.targets()
		if !ok || len(targets) == 0 {
			return
		}
		target := targets[(op.B/3)%len(targets)]
		action, state := e.actions[(op.B/5)%len(e.actions)], simStates[op.B%len(simStates)]
		to := access.Targets{UserIDs: []string{target[len("user:"):]}}
		if target[:5] == "role:" {
			to = access.Targets{RoleIDs: []string{target[len("role:"):]}}
		}
		rule := w.m.rule(e.kind+":"+e.id, target)
		allow, deny := rule.allow.Without(action), rule.deny.Without(action)
		if state == access.StateAllow {
			allow = allow.With(action)
		}
		if state == access.StateDeny {
			deny = deny.With(action)
		}
		// Whoever manages the entity sets its rules, and gives nothing they do not hold there themselves.
		gives := (allow.Has(action) && !rule.allow.Has(action)) || (rule.deny.Has(action) && !deny.Has(action))
		may := w.m.can(a, e.manage, w.project, e.chain...) && (!gives || w.m.can(a, action, w.project, e.chain...))
		if e.kind != "project" {
			may = may && w.m.can(a, permissions.DocsRead, w.project, e.chain...) || w.m.owner(a.actor.ID) && w.m.can(a, e.manage, w.project)
		}
		err := w.svc.accessSvc.SetRules(w.as(a), a.actor.ID, e.kind, []string{e.id}, to, []permissions.Action{action}, state)
		w.classified("set a rule", err)
		if may != (err == nil) {
			w.violate("a rule is set by who manages the entity, and gives nothing its giver does not hold", "%s set %s %s on a %s for a %s: may=%v, got %v", a.name, action, state, e.kind, target[:4], may, err)
			return
		}
		if err != nil {
			return
		}
		rule.allow, rule.deny = allow, deny
		var storedAllow, storedDeny string
		err = w.db.QueryRow(`SELECT allow, deny FROM permission_overwrites WHERE resource_type = ? AND resource_id = ? AND COALESCE(user_id, role_id) = ?`, e.kind, e.id, target[5:]).
			Scan(&storedAllow, &storedDeny)
		if errors.Is(err, sql.ErrNoRows) {
			storedAllow, storedDeny, err = "[]", "[]", nil
		}
		if err != nil || !simSameSet(storedAllow, allow) || !simSameSet(storedDeny, deny) {
			w.violate("a rule is stored as it was set", "%s %s: allow %s, deny %s (%v)", e.kind, action, storedAllow, storedDeny, err)
		}
	}},
}

// simSameSet reports whether the stored JSON list names exactly the set's actions.
func simSameSet(stored string, want permissions.Set) bool {
	var names []string
	if err := json.Unmarshal([]byte(stored), &names); err != nil {
		return false
	}
	got := permissions.SetOfStrings(names)
	for _, a := range permissions.AllActions() {
		if got.Has(a) != want.Has(a) {
			return false
		}
	}
	return true
}
