package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/mcp"
)

// wholeLists names each list tool no TestRows_ case counts, and each mcptool.Paginate call (keyed by the tool it serves,
// else "path:Func"), with why reading the whole set is fine. A reason that starts with a ticket key is a list that grows.
var wholeLists = map[string]string{
	"account_list":              "bounded by the team: one row per account on the instance",
	"automation_list":           "configuration rows: a workspace's defaults and the automations its people wrote",
	"botwebhook_list":           "bounded by N: one conversation's bots, at most ten live, and those people deleted by hand",
	"computer_list":             "configuration rows: the caller's own paired computers",
	"dns_record_list":           "external API: one zone's records as Cloudflare answers them",
	"dns_tunnel_list":           "configuration rows: the tunnels Nexul manages, or with id the one asked for",
	"dns_zone_list":             "external API: the zones the connected Cloudflare account can edit",
	"exposure_list":             "configuration rows: one per hostname someone exposed",
	"gateway_list":              "configuration rows: the gateways Nexul deployed",
	"invitation_list":           "bounded by the team: one per invitation link the caller may manage",
	"machine_list":              "configuration rows: the machines the caller sees, already chosen in SQL (TestRows_MachineListsReadOnlyTheMachinesTheCallerSees)",
	"mention_search":            "bounded by N: mentionSearchScan hits, or the refs the caller sent",
	"permission_overwrite_list": "bounded by the team: one resource's rules, at most one per person and one per role (TestRows_PermissionOverwriteListReadsOnlyItsRulesPeople)",
	"play_list":                 "configuration rows: a workspace's plays",
	"stack_list":                "bounded by N: with templates, the service templates bundled in the binary; its stacks page in SQL",
	"pipeline_list":             "configuration rows: a workspace's pipelines, 100 at most",
	"project_list":              "configuration rows: a workspace's projects",
	"pull_request_list":         "external API: the git provider's newest prScan pull requests",
	"repository_list":           "external API: the repositories the caller's GitHub account can open, cached for a minute, or a connected git host's first 1,000",
	"workspace_list":            "bounded by the team: the workspaces the caller belongs to",

	"internal/automations/mcp.go:readAutomation":                      "bounded by N: one automation's versions, without code, that someone pushed and made active",
	"internal/mcp/composite/workspaces.go:workspaceWithRoles":         "bounded by N: the one workspace asked for by id",
	"internal/mcp/composite/workspaces_archive.go:archivedWorkspaces": "bounded by the team: the workspaces an Owner archived by hand",
	"internal/mentions/mcp.go:find":                                   "bounded by N: 50 hits of one kind, or findPerKind of each",
	"internal/workspace/notification_mcp.go:destinationList":          "bounded by N: a workspace's destinations, or one destination's last DeliveryLogSize sends",
}

// wholeRoutes names each HTTP list route that still answers its whole list when asked without paging parameters, with
// why; ADR 0140 lets those stand, and each is a route in testdata/mcp_parity.txt.
var wholeRoutes = map[string]string{
	"GET /api/chat/conversations":  "opt-in paging: limit or offset answer one window, and kind narrows either answer; without them the route answers every conversation the caller reads, as the phone app and callers before paging expect",
	"GET /api/deploys":             "opt-in paging: limit, offset or workspace_id answer one window; without them the route answers every deploy the caller reads, as callers before paging expect",
	"GET /api/stacks":              "configuration rows: the topology canvas and the pickers draw every stack in scope, already chosen in SQL",
	"GET /api/stacks/catalog":      "opt-in paging: limit or offset answer one window with its totals; without them the route answers every stack the caller reads, as the phone app expects",
	"GET /api/stacks/{id}/deploys": "opt-in paging: limit, offset or status answer one window with the last healthy deploy; without them the route answers the stack's whole history, as older phone apps expect",
}

// The trees whose non-test Go may page a list in memory.
var paginateRoots = []string{"internal", "ee", "server", "cmd", "runner"}

const listsInSQL = "a list reads one page in SQL with access in the query (ADR 0140): count its rows over thousands in a " +
	"TestRows_ case (server/cmd/list_paging_test.go), or list it in wholeLists with why it cannot grow"

// TestListTools_EachReadsItsPageInSQLOrSaysWhyItIsWhole: every registered *_list tool is counted by a TestRows_ case or
// listed in wholeLists, every mcptool.Paginate call is listed, and no entry outlives what it names.
func TestListTools_EachReadsItsPageInSQLOrSaysWhyItIsWhole(t *testing.T) {
	t.Parallel()
	registered := toolProperties(t, mcp.New(mcp.RegistryOptions{}), "")
	assert.Greater(t, len(registered), 100, "the guard reads the whole registry")
	counted := testRowsTools(t, registered)
	for name := range registered {
		if !strings.HasSuffix(name, "_list") {
			continue
		}
		_, whole := wholeLists[name]
		assert.Truef(t, counted[name] || whole, "%s: %s", name, listsInSQL)
	}

	paginated := paginateSites(t, registered)
	for key, at := range paginated {
		_, whole := wholeLists[key]
		assert.Truef(t, whole, "%s pages a whole list in memory with mcptool.Paginate (%s): %s", key, strings.Join(at, ", "), listsInSQL)
	}
	for key := range wholeLists {
		_, isTool := registered[key]
		_, pages := paginated[key]
		assert.Truef(t, pages || (isTool && !counted[key]), "wholeLists[%q] names no uncounted list tool and no mcptool.Paginate call: delete the entry", key)
	}
}

// TestWholeRoutes_EachIsARoute: no wholeRoutes entry outlives the route it names.
func TestWholeRoutes_EachIsARoute(t *testing.T) {
	t.Parallel()
	ledger, err := os.ReadFile(filepath.Join("testdata", "mcp_parity.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for route := range wholeRoutes {
		assert.Containsf(t, "\n"+string(ledger), "\n"+route+" ", "wholeRoutes[%q] names no route: delete the entry", route)
	}
}

// testRowsTools is every registered tool a TestRows_ function in this package names.
func testRowsTools(t *testing.T, registered map[string][]string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	counted := map[string]bool{}
	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(fn.Name.Name, "TestRows_") {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if name, ok := stringLit(n); ok {
					if _, ok := registered[name]; ok {
						counted[name] = true
					}
				}
				return true
			})
		}
	}
	return counted
}

// paginateSites is each mcptool.Paginate call in non-test Go, keyed by the registered tool whose mcptool.New holds it,
// else by "path:Func", with the lines it is on.
func paginateSites(t *testing.T, registered map[string][]string) map[string][]string {
	t.Helper()
	repo := filepath.Join("..", "..")
	sites := map[string][]string{}
	for _, dir := range paginateRoots {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(repo, path)
			if err != nil {
				return err
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			for key, lines := range paginateCalls(fset, file, filepath.ToSlash(rel), registered) {
				sites[key] = append(sites[key], lines...)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	return sites
}

// paginateCalls keys each mcptool.Paginate call in file by the innermost registered mcptool.New around it, else by
// rel:Func of its declaration.
func paginateCalls(fset *token.FileSet, file *ast.File, rel string, registered map[string][]string) map[string][]string {
	out := map[string][]string{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		var stack []ast.Node
		ast.Inspect(fn, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			if !isSelectorCall(n, "mcptool", "Paginate") {
				return true
			}
			key := rel + ":" + fn.Name.Name
			for _, outer := range slices.Backward(stack) {
				if name, ok := newToolName(outer); ok {
					if _, ok := registered[name]; ok {
						key = name
						break
					}
				}
			}
			out[key] = append(out[key], rel+":"+strconv.Itoa(fset.Position(n.Pos()).Line))
			return true
		})
	}
	return out
}

// newToolName is the name a mcptool.New("name", …) call registers.
func newToolName(n ast.Node) (string, bool) {
	if !isSelectorCall(n, "mcptool", "New") {
		return "", false
	}
	return stringLit(n.(*ast.CallExpr).Args[0])
}

func isSelectorCall(n ast.Node, pkg, fn string) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return false
	}
	if idx, ok := call.Fun.(*ast.IndexExpr); ok {
		call = &ast.CallExpr{Fun: idx.X, Args: call.Args}
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != fn {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

func stringLit(n ast.Node) (string, bool) {
	lit, ok := n.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// TestListToolsGuard_KeysEachPaginateCall runs the walk over source it must key, so a walk that stopped finding calls
// fails here and not in a review.
func TestListToolsGuard_KeysEachPaginateCall(t *testing.T) {
	t.Parallel()
	src := `package p
func MCPTools() []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("widget_list", "", "", mcptool.Hints{}, func(ctx context.Context, in listIn) (any, error) { return mcptool.Paginate(all, in.PageArgs), nil }),
		mcptool.New("widget_get", "", "", mcptool.Hints{}, func(ctx context.Context, in listIn) (any, error) { return mcptool.Paginate[int](all, in.PageArgs), nil }),
	}
}
func helper(in listIn) any { return mcptool.Paginate(all, in.PageArgs) }
func unrelated() any { return other.Paginate(all) }`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := paginateCalls(fset, file, "internal/p/mcp.go", map[string][]string{"widget_list": nil})
	want := map[string][]string{
		"widget_list":                {"internal/p/mcp.go:4"},
		"internal/p/mcp.go:MCPTools": {"internal/p/mcp.go:5"},
		"internal/p/mcp.go:helper":   {"internal/p/mcp.go:8"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("keyed %v, want %v", got, want)
	}
}
