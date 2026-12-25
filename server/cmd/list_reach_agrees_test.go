package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ruleState is what one rule says about an action and about the read it needs: "" nothing, "allow" or "deny".
type ruleState struct{ act, read string }

func ruleStates() []ruleState {
	var out []ruleState
	for _, act := range []string{"", "allow", "deny"} {
		for _, read := range []string{"", "allow", "deny"} {
			out = append(out, ruleState{act, read})
		}
	}
	return out
}

// reachSeed writes the projects, stacks, docs and rules of one exhaustive comparison in a single transaction.
type reachSeed struct {
	t         *testing.T
	tx        *sql.Tx
	act, read string
}

func (s reachSeed) exec(query string, args ...any) {
	s.t.Helper()
	_, err := s.tx.Exec(query, args...)
	require.NoError(s.t, err)
}

// rule gives the role everyone holds st on one entity, and on a project the right to open it.
func (s reachSeed) rule(kind, id string, st ruleState) {
	s.t.Helper()
	sides := map[string][]string{"allow": {}, "deny": {}}
	if kind == "project" {
		sides["allow"] = append(sides["allow"], "projects:open")
	}
	sides[st.act] = append(sides[st.act], s.act)
	sides[st.read] = append(sides[st.read], s.read)
	allow, err := json.Marshal(sides["allow"])
	require.NoError(s.t, err)
	deny, err := json.Marshal(sides["deny"])
	require.NoError(s.t, err)
	s.exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, allow, deny, created_at, updated_at) VALUES (?,?,'role','role-probe',?,?,1,1)`, kind, id, string(allow), string(deny))
}

func (s reachSeed) project(id string, position int, st ruleState) {
	s.t.Helper()
	s.exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES (?,?,?,?,?,1,1)`, id, id, strings.ToUpper(id), position, wsDefault)
	s.rule("project", id, st)
}

// people adds four members holding the probe role, whose own second role gives each mix of the action and its read.
func (s reachSeed) people() []string {
	s.t.Helper()
	s.exec(`INSERT INTO roles (id, workspace_id, name, permissions, is_owner_role, created_at, updated_at) VALUES ('role-probe',?,'Probe','[]',0,1,1)`, wsDefault)
	var users []string
	for i, holds := range [][]string{{}, {s.act}, {s.read}, {s.act, s.read}} {
		user, role := fmt.Sprintf("u-reach-%d", i), fmt.Sprintf("role-reach-%d", i)
		held, err := json.Marshal(grant(holds...))
		require.NoError(s.t, err)
		s.exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES (?,?,1,1)`, user, user)
		s.exec(`INSERT INTO workspace_members (user_id, workspace_id, created_at) VALUES (?,?,1)`, user, wsDefault)
		s.exec(`INSERT INTO roles (id, workspace_id, name, permissions, is_owner_role, created_at, updated_at) VALUES (?,?,?,?,0,1,1)`, role, wsDefault, role, string(held))
		s.exec(`INSERT INTO member_roles (user_id, workspace_id, role_id, created_at) VALUES (?,?,?,1), (?,?,'role-probe',2)`, user, wsDefault, role, user, wsDefault)
		users = append(users, user)
	}
	return users
}

// TestStackReach_AgreesWithTheCheckOnEveryRulePair: every pair of a project's rule and a stack's own, for people holding
// each mix of the action and stacks:read, so a list never names a stack or a deploy the read alone answers 404 for.
func TestStackReach_AgreesWithTheCheckOnEveryRulePair(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	tx, err := f.db.Begin()
	require.NoError(t, err)
	s := reachSeed{t: t, tx: tx, act: "deploys:read", read: "stacks:read"}
	users := s.people()
	projectOf := map[string]string{}
	for i, p := range ruleStates() {
		project := fmt.Sprintf("p%d", i)
		s.project(project, i+50, p)
		for j, own := range ruleStates() {
			stack := fmt.Sprintf("%s-s%d", project, j)
			s.exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES (?,?,?,?,'m1','run',1,1)`, stack, project, stack, stack)
			s.rule("stack", stack, own)
			projectOf[stack] = project
		}
	}
	require.NoError(t, tx.Commit())
	for _, action := range []permissions.Action{permissions.DeploysRead, permissions.StacksRead} {
		for _, user := range users {
			reach, _, err := f.svc.accessSvc.CallerStacks(as(user), "", action)
			require.NoError(t, err)
			for stack, project := range projectOf {
				want := f.svc.accessSvc.RequireStack(as(user), project, stack, action) == nil
				listed := slices.Contains(reach.ProjectIDs, project) && !slices.Contains(reach.Denied, stack) || slices.Contains(reach.Allowed, stack)
				assert.Equal(t, want, listed, "the %s list, %s, %s", action, user, stack)
				assert.Equal(t, want, f.svc.accessSvc.CanStack(as(user), user, stack, action), "CanStack %s, %s, %s", action, user, stack)
			}
		}
	}
}

// TestDocReach_AgreesWithTheCheckOnEveryRuleChain is the same for docs, through the folder between project and doc, and
// for a trashed doc whose folder is gone since: only the project's rules and its own reach it.
func TestDocReach_AgreesWithTheCheckOnEveryRuleChain(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	tx, err := f.db.Begin()
	require.NoError(t, err)
	s := reachSeed{t: t, tx: tx, act: "docs:delete", read: "docs:read"}
	users := s.people()
	type place struct{ id, folder, project string }
	var all []place
	for i, p := range ruleStates() {
		project := fmt.Sprintf("p%d", i)
		s.project(project, i+50, p)
		for j, outer := range ruleStates() {
			folder := fmt.Sprintf("%s-f%d", project, j)
			s.exec(`INSERT INTO doc_folders (id, project_id, name, created_at, updated_at) VALUES (?,?,?,1,1)`, folder, project, folder)
			s.rule("folder", folder, outer)
			for k, own := range ruleStates() {
				doc := fmt.Sprintf("%s-d%d", folder, k)
				s.exec(`INSERT INTO docs (id, title, body, project_id, folder_id, created_at, updated_at) VALUES (?,?,'{}',?,?,1,1)`, doc, doc, project, folder)
				s.rule("doc", doc, own)
				all = append(all, place{doc, folder, project})
			}
		}
		for k, own := range ruleStates() {
			doc := fmt.Sprintf("%s-gone-d%d", project, k)
			s.exec(`INSERT INTO docs (id, title, body, project_id, folder_id, deleted_at, deleted_by, created_at, updated_at) VALUES (?,?,'{}',?,'folder-gone',1,'u-owner',1,1)`, doc, doc, project)
			s.rule("doc", doc, own)
			all = append(all, place{doc, "folder-gone", project})
		}
	}
	require.NoError(t, tx.Commit())
	ids := make([]string, len(all))
	for i, d := range all {
		ids[i] = d.id
	}
	for _, action := range []permissions.Action{permissions.DocsDelete, permissions.DocsRead} {
		for _, user := range users {
			can, err := f.svc.accessSvc.CanDocs(as(user), user, "", ids, action)
			require.NoError(t, err)
			reach, err := f.svc.accessSvc.DocsWith(as(user), user, "", action)
			require.NoError(t, err)
			for _, d := range all {
				// The trash is reached by docs:delete alone.
				if d.folder == "folder-gone" && action != permissions.DocsDelete {
					continue
				}
				folder := slices.Contains(reach.ProjectIDs, d.project) && !slices.Contains(reach.DeniedFolders, d.folder) || slices.Contains(reach.AllowedFolders, d.folder)
				listed := folder && !slices.Contains(reach.Denied, d.id) || slices.Contains(reach.Allowed, d.id)
				assert.Equal(t, can[d.id], listed, "the %s list, %s, %s", action, user, d.id)
			}
		}
	}
}

// TestDeployList_LeavesOutADeployItsReaderCannotOpen: a rule denying a project's stacks takes their deploys off both
// doors' lists, names, refs and statuses included.
func TestDeployList_LeavesOutADeployItsReaderCannotOpen(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	now := time.Now()
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+project+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	require.NoError(t, c.store.Stacks.Create(t.Context(), &deploy.Stack{ID: "stack-shop", ProjectID: project, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, c.store.Deploys.Create(t.Context(), &deploy.Deploy{ID: "deploy-shop", StackID: "stack-shop", Service: "shop", Status: deploy.StatusHealthy, CreatedAt: now, UpdatedAt: now}))
	lists := func() map[string]string {
		out := map[string]string{"deploy_list": callTool(t, c.h, c.everyBits, "deploy_list", `{}`)}
		for _, path := range []string{"/api/deploys?limit=10", "/api/deploys?workspace_id=workspace-default&limit=10"} {
			out[path] = callAPI(t, c.h, http.MethodGet, path, c.everyBits, "").Body.String()
		}
		return out
	}
	for door, body := range lists() {
		require.Contains(t, body, "deploy-shop", door)
	}

	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+project+`"],"user_ids":["u-carol"],"actions":["stacks:read"],"state":"deny"}`)

	require.Equal(t, http.StatusNotFound, callAPI(t, c.h, http.MethodGet, "/api/deploys/deploy-shop", c.everyBits, "").Code)
	for door, body := range lists() {
		assert.NotContains(t, body, "deploy-shop", door)
	}
}
