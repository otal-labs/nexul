package boundaries_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Where an identity.OwnDevice is made (ADR 0309): identity makes it, httpx hands it to an HTTP handler and identitytest
// to a test. Everywhere else the type is only ever a parameter, so no helper, MCP tool or stored value passes one on.
var proofMakers = []string{
	"internal/platform/identity/identity.go",
	"internal/platform/identity/identitytest/identitytest.go",
	"internal/platform/httpx/httpx.go",
}

// Who says a request is a device session or came over MCP: the gateway that read its credential, and the import runner
// replaying the session its import was started in. Any other writer would be making the proof by another road.
var sessionWriters = []string{
	"server/cmd/main.go",
	"internal/imports/runner.go",
}

// The trees that hold server code; a guard over internal/ alone missed the adapters beside it.
var goRoots = []string{"internal", "ee", "server", "cmd", "runner"}

func TestOwnDevice_IsMadeAndMarkedOnlyWhereAllowed(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	var found []string
	for _, dir := range goRoots {
		err := filepath.WalkDir(filepath.Join(repo, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(repo, path)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			found = append(found, ownDeviceMisuse(file, filepath.ToSlash(rel))...)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	if len(found) > 0 {
		t.Fatalf("a person's decision is proved by httpx.OwnDevice in an HTTP handler and passed on as a parameter (ADR 0309):\n%s", strings.Join(found, "\n"))
	}
}

// TestOwnDeviceGuard_FlagsEachMisuse runs the guard over source it must refuse and source it must let through, so a
// guard that stopped looking fails here and not in a review.
func TestOwnDeviceGuard_FlagsEachMisuse(t *testing.T) {
	const head = "package p\n"
	for _, tc := range []struct {
		name, rel, src, want string
	}{
		{"an MCP tool making the proof", "internal/memories/mcp.go", `func f(ctx context.Context) { _, _ = identity.OwnDeviceFrom(ctx) }`, "makes an identity.OwnDevice"},
		{"a helper making it for an MCP tool", "internal/memories/usecase.go", `func ownFrom(ctx context.Context) bool { _, ok := identity.OwnDeviceFrom(ctx); return ok }`, "makes an identity.OwnDevice"},
		{"the shared MCP package making it", "internal/platform/mcptool/mcptool.go", `func f(ctx context.Context) { identity.OwnDeviceFrom(ctx) }`, "makes an identity.OwnDevice"},
		{"an adapter outside internal making it", "ee/branding/mcp.go", `func f(ctx context.Context) { identity.OwnDeviceFrom(ctx) }`, "makes an identity.OwnDevice"},
		{"an MCP file asking the HTTP helper", "server/cmd/mcp.go", `func f(w http.ResponseWriter, r *http.Request) { own, ok := httpx.OwnDevice(w, r, nil); _, _ = own, ok }`, "asks for the proof in an MCP adapter"},
		{"the test helper in production", "ee/branding/mcp.go", `import "github.com/otal-labs/nexul/internal/platform/identity/identitytest"`, "imports identitytest outside a test"},
		{"a literal that sets Session", "internal/plays/run.go", `var a = identity.Actor{ID: "u", Session: true}`, "writes Actor.Session"},
		{"a literal in a list that sets Session", "internal/plays/run.go", `var as = []identity.Actor{{Session: true}}`, "writes Actor.Session"},
		{"an assignment that sets Session", "internal/plays/run.go", `func f(a identity.Actor) { a.Session = true }`, "writes Actor.Session"},
		{"an assignment that clears MCP", "internal/plays/run.go", `func f(a identity.Actor) { a.MCP = false }`, "writes Actor.MCP"},
		{"a proof nobody made", "internal/docs/handler.go", `func f() { s.Purge(identity.OwnDevice{}, "d") }`, "is not a parameter"},
		{"a proof declared empty", "internal/docs/handler.go", `func f() { var own identity.OwnDevice; s.Purge(own, "d") }`, "is not a parameter"},
		{"a proof kept in a struct", "internal/docs/usecase.go", `type job struct{ own identity.OwnDevice }`, "is not a parameter"},
		{"a proof sent down a channel", "internal/docs/usecase.go", `var queue chan identity.OwnDevice`, "is not a parameter"},
		{"a proof returned by a helper", "internal/docs/usecase.go", `func own(r *http.Request) identity.OwnDevice { panic(1) }`, "is not a parameter"},
		{"a dropped refusal", "internal/docs/handler.go", `func f(w http.ResponseWriter, r *http.Request) { own, _ := httpx.OwnDevice(w, r, errPurge); s.Purge(own, "d") }`, "drops whether the proof was made"},
		{"a handler that asks and checks", "internal/docs/handler.go", `func f(w http.ResponseWriter, r *http.Request) { own, ok := httpx.OwnDevice(w, r, errPurge); if !ok { return }; s.Purge(own, "d") }`, ""},
		{"a use-case that takes it", "internal/docs/usecase.go", `func (s *Service) Purge(own identity.OwnDevice, id string) error { ctx := own.Context(); return s.purge(ctx, id) }`, ""},
		{"an interface that names it", "internal/docs/handler.go", `type purger interface { Purge(identity.OwnDevice, string) error }`, ""},
		{"a use-case that only asks the question", "internal/memories/usecase.go", `func f(a identity.Actor) bool { return a.OnOwnDevice() && a.Session }`, ""},
		{"the gateway that read the credential", "server/cmd/main.go", `var a = identity.Actor{Session: true, MCP: true}`, ""},
		{"another type's Session", "internal/pairing/guest_run.go", `var t = harness.Target{Session: s}`, ""},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), tc.rel, head+tc.src, 0)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		found := strings.Join(ownDeviceMisuse(file, tc.rel), "\n")
		if tc.want == "" && found != "" {
			t.Errorf("%s: flagged what is allowed: %s", tc.name, found)
		}
		if tc.want != "" && !strings.Contains(found, tc.want) {
			t.Errorf("%s: want %q, found %q", tc.name, tc.want, found)
		}
	}
}

func named(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == pkg
}

// ownGuard reads one non-test file at rel for every way it makes, keeps or forges the proof outside the allowed places.
type ownGuard struct {
	rel                string
	maker, writer, mcp bool
	params             map[ast.Expr]bool
	found              []string
}

func (g *ownGuard) flag(what string) { g.found = append(g.found, g.rel+" "+what) }

func (g *ownGuard) selector(x *ast.SelectorExpr) {
	if x.Sel.Name == "OwnDeviceFrom" && !g.maker {
		g.flag("makes an identity.OwnDevice: only httpx.OwnDevice hands one out, to an HTTP handler")
	}
	if g.mcp && named(x, "httpx", "OwnDevice") {
		g.flag("asks for the proof in an MCP adapter: an MCP call is an agent's, so the tool answers the act's refusal")
	}
	if named(x, "identity", "OwnDevice") && !g.params[x] && !g.maker {
		g.flag("writes identity.OwnDevice where it is not a parameter: a proof is never built, kept, queued or returned")
	}
}

func (g *ownGuard) assign(x *ast.AssignStmt) {
	if call, ok := x.Rhs[0].(*ast.CallExpr); ok && len(x.Lhs) == 2 && named(call.Fun, "httpx", "OwnDevice") {
		if id, ok := x.Lhs[1].(*ast.Ident); ok && id.Name == "_" {
			g.flag("drops whether the proof was made: return when httpx.OwnDevice reports false")
		}
	}
	for _, l := range x.Lhs {
		sel, ok := l.(*ast.SelectorExpr)
		if ok && !g.writer && (sel.Sel.Name == "Session" || sel.Sel.Name == "MCP") {
			g.flag("writes Actor." + sel.Sel.Name + ": only the gateway that read the credential says how a request came in")
		}
	}
}

func ownDeviceMisuse(file *ast.File, rel string) []string {
	g := &ownGuard{rel: rel, maker: slices.Contains(proofMakers, rel), writer: slices.Contains(sessionWriters, rel),
		mcp: strings.Contains(strings.ToLower(rel), "mcp"), params: map[ast.Expr]bool{}}
	for _, spec := range file.Imports {
		if strings.HasSuffix(strings.Trim(spec.Path.Value, `"`), "/identity/identitytest") {
			g.flag("imports identitytest outside a test")
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if ft, ok := n.(*ast.FuncType); ok && ft.Params != nil {
			for _, p := range ft.Params.List {
				g.params[p.Type] = true
			}
		}
		return true
	})
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			g.selector(x)
		case *ast.CompositeLit:
			if !g.writer {
				g.found = append(g.found, actorWrites(x, rel, false)...)
			}
		case *ast.AssignStmt:
			g.assign(x)
		}
		return true
	})
	return g.found
}

// actorWrites finds Session and MCP set in an identity.Actor literal, the elements of a list or map of them included.
func actorWrites(lit *ast.CompositeLit, rel string, actor bool) []string {
	var found []string
	elems := false
	switch t := lit.Type.(type) {
	case nil:
	case *ast.ArrayType:
		actor, elems = false, named(t.Elt, "identity", "Actor")
	case *ast.MapType:
		actor, elems = false, named(t.Value, "identity", "Actor")
	default:
		actor = named(t, "identity", "Actor")
	}
	for _, e := range lit.Elts {
		kv, isKV := e.(*ast.KeyValueExpr)
		if key, ok := keyName(kv, isKV); ok && actor && (key == "Session" || key == "MCP") {
			found = append(found, rel+" writes Actor."+key+": only the gateway that read the credential says how a request came in")
		}
		value := e
		if isKV {
			value = kv.Value
		}
		if inner, ok := value.(*ast.CompositeLit); ok && inner.Type == nil {
			found = append(found, actorWrites(inner, rel, elems)...)
		}
	}
	return found
}

func keyName(kv *ast.KeyValueExpr, ok bool) (string, bool) {
	if !ok {
		return "", false
	}
	id, ok := kv.Key.(*ast.Ident)
	if !ok {
		return "", false
	}
	return id.Name, true
}
