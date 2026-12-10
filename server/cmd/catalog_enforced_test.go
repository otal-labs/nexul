package main

import (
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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// catalogOnly are the files that list actions without checking any: this package, the role templates, the token
// scope table and the route table.
var catalogOnly = []string{"internal/platform/permissions/", "internal/roles/template.go", "internal/integrations/gateway.go", "server/cmd/route_permissions.go"}

// checkedInCode is every catalog action named, by its constant or its value, in a non-test Go file under root outside
// the catalog's own lists: the actions some use-case checks.
func checkedInCode(t *testing.T, root string) map[permissions.Action]bool {
	t.Helper()
	names := actionConstants(t, filepath.Join(root, "internal", "platform", "permissions", "permissions.go"))
	used := map[permissions.Action]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, path)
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
				v, _ := strconv.Unquote(lit.Value)
				out[name.Name] = permissions.Action(v)
			}
		}
		return true
	})
	return out
}

// unenforcedPending are the catalog actions nothing checks yet, each waiting on the owner's decision in its ticket.
var unenforcedPending = map[permissions.Action]string{"members:read": "NEXUL-430", "roles:read": "NEXUL-430"}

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
			if !enforced[info.Value] && integrations.ScopeAllows(method, path, []string{string(info.Value)}) {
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

// TestCatalog_DeletingAMemberOrRoleTakesDelete: the role editor's Delete boxes on members and roles hold: a role with
// write and without delete removes no member, cancels no invite and deletes no role, and the Owner still does all three.
func TestCatalog_DeletingAMemberOrRoleTakesDelete(t *testing.T) {
	t.Parallel()
	v := newViewAsFixture(t)
	owner := v.sessions[uOwner]
	rec := v.do(t, uOwner, http.MethodPost, "/api/workspaces/"+wsDefault+"/roles", `{"name":"Spare"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	spare := decodeBody[struct{ ID string }](t, rec).ID
	require.NoError(t, v.f.store.Allowlist.Add(t.Context(), "carol"))
	rec = v.do(t, uOwner, http.MethodPost, "/api/workspaces/"+wsDefault+"/members", `{"login":"carol","role_id":"role-plain"}`)
	require.Less(t, rec.Code, 300, rec.Body.String())

	for _, call := range []struct{ method, path string }{
		{http.MethodDelete, "/api/workspaces/" + wsDefault + "/members/" + uReader},
		{http.MethodDelete, "/api/workspaces/" + wsDefault + "/invites/carol"},
		{http.MethodDelete, "/api/workspaces/" + wsDefault + "/roles/" + spare},
	} {
		rec := v.do(t, uManager, call.method, call.path, "")
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s by a role with write and without delete: %s", call.method, call.path, rec.Body.String())
		rec = v.doWith(t, owner, call.method, call.path, "")
		assert.Equal(t, http.StatusNoContent, rec.Code, "%s %s by the Owner: %s", call.method, call.path, rec.Body.String())
	}
}
