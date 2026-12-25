package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// catalogOnly are the files that list actions without checking any: this package, the role templates, the token
// scope table and the route table.
var catalogOnly = []string{"internal/platform/permissions/", "internal/roles/template.go", "internal/integrations/gateway.go", "internal/integrations/scopes_before.go", "server/cmd/route_permissions.go"}

// checkedInCode is every catalog action named, by its constant or its value, in a non-test Go file under root outside
// the catalog's own lists: the actions some use-case checks.
func checkedInCode(t *testing.T, root string) map[permissions.Action]bool {
	t.Helper()
	names := actionConstants(t, filepath.Join(root, "internal", "platform", "permissions", "permissions.go"))
	used := map[permissions.Action]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, path) //nolint:errcheck // WalkDir yields only paths under root
		rel = filepath.ToSlash(rel)
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "sqlcgen"):
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || listsOnly(rel):
			return nil
		}
		return markNamed(path, names, used)
	})
	if err != nil {
		t.Fatal(err)
	}
	return used
}

// markNamed marks each action the file at path names by its constant or its value.
func markNamed(path string, names map[string]permissions.Action, used map[permissions.Action]bool) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for name, action := range names {
		if strings.Contains(string(src), "permissions."+name) || strings.Contains(string(src), strconv.Quote(string(action))) {
			used[action] = true
		}
	}
	return nil
}

func listsOnly(rel string) bool {
	for _, p := range catalogOnly {
		if strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

// actionConstants maps each exported permissions.Action constant's name in this package to its value.
func actionConstants(t *testing.T, file string) map[string]permissions.Action {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]permissions.Action{}
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Values) != len(spec.Names) {
			return true
		}
		for i, name := range spec.Names {
			if lit, ok := spec.Values[i].(*ast.BasicLit); ok && name.IsExported() {
				v, _ := strconv.Unquote(lit.Value) //nolint:errcheck // the parser hands over only valid string literals
				out[name.Name] = permissions.Action(v)
			}
		}
		return true
	})
	return out
}

// unenforcedPending are the catalog actions nothing checks yet, each waiting on the owner's decision in its ticket.
var unenforcedPending = map[permissions.Action]string{
	"repositories:write": "finding a repository and attaching one take projects:create and projects:write; drop it, or give it something to do",
}

// TestCatalog_EveryActionIsEnforced: each action a role or a token can be granted is checked by some use-case, or is the
// scope some real route asks a token for, so no box in the role or token editor guards nothing.
func TestCatalog_EveryActionIsEnforced(t *testing.T) {
	t.Parallel()
	h, _, _ := newRouter(t)
	routes := allRoutes(t, h)
	enforced := checkedInCode(t, filepath.Join("..", ".."))
	for _, info := range permissions.Catalog() {
		for _, route := range routes {
			method, path, _ := strings.Cut(route, " ")
			if !enforced[info.Value] && integrations.RequireScope(method, path, []string{string(info.Value)}) == nil {
				enforced[info.Value] = true
			}
		}
		if _, pending := unenforcedPending[info.Value]; pending == !enforced[info.Value] {
			continue
		}
		if enforced[info.Value] {
			t.Errorf("%s is enforced now; drop it from unenforcedPending", info.Value)
			continue
		}
		t.Errorf("%s is in the catalog, but no use-case checks it and no route asks a token for it", info.Value)
	}
}

// TestCatalog_RemovingAMemberOrRoleOnlyEverRefusesMore grids every shape a role can take over the two bits of members
// and of roles, every shipped template and the Owner: removing a member, cancelling an invite and deleting a role now
// take write and delete, where they took write alone, so a role does them only if it holds both, and none gains one.
func TestCatalog_RemovingAMemberOrRoleOnlyEverRefusesMore(t *testing.T) {
	t.Parallel()
	v := newViewAsFixture(t)
	ctx := t.Context()
	bits := []permissions.Action{permissions.MembersWrite, permissions.MembersDelete, permissions.RolesWrite, permissions.RolesDelete}
	type shape struct {
		name  string
		perms permissions.Set
	}
	var shapes []shape
	for mask := range 1 << len(bits) {
		var held []permissions.Action
		for i, b := range bits {
			if mask&(1<<i) != 0 {
				held = append(held, b)
			}
		}
		shapes = append(shapes, shape{fmt.Sprintf("bits %v", held), permissions.SetOf(held...)})
	}
	for _, tpl := range roles.ShippedTemplates() {
		shapes = append(shapes, shape{"template " + tpl.Body.Name, tpl.Body.Permissions})
	}
	now := time.Now()
	for i, sh := range shapes {
		actor, member, invitee := fmt.Sprintf("u-grid-%d", i), fmt.Sprintf("u-gone-%d", i), fmt.Sprintf("invitee-%d", i)
		for _, id := range []string{actor, member} {
			_, _, err := v.f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: id})
			require.NoError(t, err)
		}
		role := &roles.Role{ID: fmt.Sprintf("role-grid-%d", i), WorkspaceID: wsDefault, Name: fmt.Sprintf("Grid %d", i), Permissions: sh.perms, CreatedAt: now, UpdatedAt: now}
		spare := &roles.Role{ID: fmt.Sprintf("role-spare-%d", i), WorkspaceID: wsDefault, Name: fmt.Sprintf("Spare %d", i), CreatedAt: now, UpdatedAt: now}
		require.NoError(t, v.f.store.Roles.Create(ctx, role))
		require.NoError(t, v.f.store.Roles.Create(ctx, spare))
		require.NoError(t, v.f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: actor, WorkspaceID: wsDefault, RoleID: role.ID, CreatedAt: now}))
		require.NoError(t, v.f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: member, WorkspaceID: wsDefault, RoleID: "role-plain", CreatedAt: now}))
		require.NoError(t, v.f.store.Allowlist.Add(ctx, invitee))
		rec := v.do(t, uOwner, http.MethodPost, "/api/workspaces/"+wsDefault+"/members", `{"login":"`+invitee+`","role_id":"role-plain"}`)
		require.Less(t, rec.Code, 300, rec.Body.String())
		session, err := v.f.svc.authSvc.CreateSession(ctx, actor)
		require.NoError(t, err)
		for _, call := range []struct {
			path         string
			write, erase permissions.Action
		}{
			{"/api/workspaces/" + wsDefault + "/members/" + member, permissions.MembersWrite, permissions.MembersDelete},
			{"/api/workspaces/" + wsDefault + "/invites/" + invitee, permissions.MembersWrite, permissions.MembersDelete},
			{"/api/workspaces/" + wsDefault + "/roles/" + spare.ID, permissions.RolesWrite, permissions.RolesDelete},
		} {
			done := v.doWith(t, session, http.MethodDelete, call.path, "").Code == http.StatusNoContent
			assert.False(t, done && !sh.perms.Has(call.write), "%s gained DELETE %s, which took %s before", sh.name, call.path, call.write)
			assert.Equal(t, sh.perms.Has(call.write) && sh.perms.Has(call.erase), done, "%s: DELETE %s", sh.name, call.path)
		}
	}
	rec := v.do(t, uOwner, http.MethodDelete, "/api/workspaces/"+wsDefault+"/members/"+uReader, "")
	assert.Equal(t, http.StatusNoContent, rec.Code, "the Owner still removes a member: %s", rec.Body.String())
}
