package boundaries_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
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

// Who attaches an actor it did not build as a literal: chat's asPerson, which only clears a token's projects. Any other
// copy of an actor re-attached could change who it names or how it came in, and pass for the person it then names.
var actorRebinders = []string{
	"internal/chat/usecase.go",
}

// The packages the guard reads by name; under another name, or dot-imported, every check below would miss them.
var guardedImports = []string{
	"github.com/otal-labs/nexul/internal/platform/identity",
	"github.com/otal-labs/nexul/internal/platform/httpx",
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest",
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

// TestOwnDeviceGuard_ReadsEveryTreeThatHoldsServerCode: a top-level directory with Go in it that the walk skips is one
// the guard never reads, so a new one has to be added to goRoots.
func TestOwnDeviceGuard_ReadsEveryTreeThatHoldsServerCode(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	entries, err := os.ReadDir(repo)
	if err != nil {
		t.Fatalf("read the repository root: %v", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || slices.Contains(goRoots, e.Name()) {
			continue
		}
		err := filepath.WalkDir(filepath.Join(repo, e.Name()), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				t.Errorf("%s holds Go the own-device guard does not read: add %q to goRoots", path, e.Name())
				return filepath.SkipAll
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", e.Name(), err)
		}
	}
	for _, dir := range []string{"internal", "ee", "server", "cmd", "runner"} {
		if !slices.Contains(goRoots, dir) {
			t.Errorf("goRoots dropped %q, which holds server code", dir)
		}
	}
}

// TestOwnDeviceGuard_FlagsEachMisuse runs the guard over source it must refuse and source it must let through, so a
// guard that stopped looking fails here and not in a review.
func TestOwnDeviceGuard_FlagsEachMisuse(t *testing.T) {
	const head = "package p\n"
	for _, tc := range []struct {
		name, rel, src, want string
	}{
		// Making the proof.
		{"an MCP tool making the proof", "internal/memories/mcp.go", `func f(ctx context.Context) { _, _ = identity.OwnDeviceFrom(ctx) }`, "makes an identity.OwnDevice"},
		{"a helper making it for an MCP tool", "internal/memories/usecase.go", `func ownFrom(ctx context.Context) bool { _, ok := identity.OwnDeviceFrom(ctx); return ok }`, "makes an identity.OwnDevice"},
		{"the shared MCP package making it", "internal/platform/mcptool/mcptool.go", `func f(ctx context.Context) { identity.OwnDeviceFrom(ctx) }`, "makes an identity.OwnDevice"},
		{"an adapter outside internal making it", "ee/branding/mcp.go", `func f(ctx context.Context) { identity.OwnDeviceFrom(ctx) }`, "makes an identity.OwnDevice"},
		{"an MCP file asking the HTTP helper", "server/cmd/mcp_handler.go", `func f(w http.ResponseWriter, r *http.Request) { own, ok := httpx.OwnDevice(w, r, nil); _, _ = own, ok }`, "asks for the proof in an MCP adapter"},
		{"a use-case asking the HTTP helper", "internal/docs/usecase.go", `func f(w http.ResponseWriter, r *http.Request) { own, ok := httpx.OwnDevice(w, r, nil); _, _ = own, ok }`, "outside an HTTP handler file"},
		{"the test helper in production", "ee/branding/mcp.go", `import "github.com/otal-labs/nexul/internal/platform/identity/identitytest"`, "imports identitytest outside a test"},
		// Reading the guarded packages under another name.
		{"identity dot-imported", "internal/plays/run.go", `import . "github.com/otal-labs/nexul/internal/platform/identity"`, "imports github.com/otal-labs/nexul/internal/platform/identity under the name ."},
		{"identity renamed", "internal/plays/run.go", `import idn "github.com/otal-labs/nexul/internal/platform/identity"`, "under the name idn"},
		{"httpx renamed", "internal/docs/handler.go", `import hx "github.com/otal-labs/nexul/internal/platform/httpx"`, "under the name hx"},
		{"identitytest dot-imported", "internal/docs/handler.go", `import . "github.com/otal-labs/nexul/internal/platform/identity/identitytest"`, "under the name ."},
		// Saying how a request came in.
		{"a literal that sets Session", "internal/plays/run.go", `var a = identity.Actor{ID: "u", Session: true}`, "writes Actor.Session"},
		{"a literal in a list that sets Session", "internal/plays/run.go", `var as = []identity.Actor{{Session: true}}`, "writes Actor.Session"},
		{"a literal in a map that sets Session", "internal/plays/run.go", `var as = map[string]identity.Actor{"a": {Session: true}}`, "writes Actor.Session"},
		{"an assignment that sets Session", "internal/plays/run.go", `func f(a identity.Actor) { a.Session = true }`, "writes Actor.Session"},
		{"an assignment that clears MCP", "internal/plays/run.go", `func f(a identity.Actor) { a.MCP = false }`, "writes Actor.MCP"},
		{"an actor literal without keys", "internal/plays/run.go", `var a = identity.Actor{"u-bob", nil, nil, "", "", nil, true, false, nil}`, "without field names"},
		// Attaching an actor it did not build.
		{"another person named on a copied actor", "internal/plays/run.go", `func f(ctx context.Context) context.Context { a, _ := identity.ActorFromCtx(ctx); a.ID = "u-bob"; a.Viewer = nil; return identity.WithActor(ctx, a) }`, "attaches an actor it did not build"},
		{"an actor decoded from JSON", "internal/plays/run.go", `func f(ctx context.Context, b []byte) context.Context { var a identity.Actor; _ = json.Unmarshal(b, &a); return identity.WithActor(ctx, a) }`, "attaches an actor it did not build"},
		{"an actor set by reflection", "internal/plays/run.go", `func f(ctx context.Context) context.Context { a, _ := identity.ActorFromCtx(ctx); reflect.ValueOf(&a).Elem().FieldByName("Session").SetBool(true); return identity.WithActor(ctx, a) }`, "attaches an actor it did not build"},
		{"an actor built under an alias", "internal/plays/run.go", `type A = identity.Actor
func f(ctx context.Context) context.Context { return identity.WithActor(ctx, A{ID: "u-bob", Session: true}) }`, "attaches an actor it did not build"},
		// Taking the proof.
		{"a proof nobody made", "internal/docs/handler.go", `func f() { s.Purge(identity.OwnDevice{}, "d") }`, "is not a parameter"},
		{"a proof declared empty", "internal/docs/handler.go", `func f() { var own identity.OwnDevice; s.Purge(own, "d") }`, "is not a parameter"},
		{"a proof kept in a struct", "internal/docs/usecase.go", `type job struct{ own identity.OwnDevice }`, "is not a parameter"},
		{"a proof sent down a channel", "internal/docs/usecase.go", `var queue chan identity.OwnDevice`, "is not a parameter"},
		{"a proof returned by a helper", "internal/docs/usecase.go", `func own(r *http.Request) identity.OwnDevice { panic(1) }`, "is not a parameter"},
		{"a dropped refusal", "internal/docs/handler.go", `func f(w http.ResponseWriter, r *http.Request) { own, _ := httpx.OwnDevice(w, r, errPurge); s.Purge(own, "d") }`, "drops whether the proof was made"},
		{"a proof beside another request's context", "internal/docs/usecase.go", `func (s *Service) F(ctx context.Context, own identity.OwnDevice, id string) error { _ = own.Context(); return s.f(ctx, id) }`, "takes the proof beside a context.Context"},
		{"a proof not first", "internal/docs/usecase.go", `func (s *Service) F(id string, own identity.OwnDevice) error { return s.f(own.Context(), id) }`, "takes the proof anywhere but first"},
		{"a proof named _", "internal/docs/usecase.go", `func (s *Service) F(_ identity.OwnDevice, id string) error { return nil }`, "names the proof _"},
		{"a proof never read", "internal/docs/usecase.go", `func (s *Service) F(own identity.OwnDevice, id string) error { return s.f(context.Background(), id) }`, "never calls own.Context()"},
		{"a function literal that never reads it", "internal/docs/usecase.go", `var f = func(own identity.OwnDevice) {}`, "never calls own.Context()"},
		{"an interface method beside a context", "internal/docs/usecase.go", `type purger interface { Purge(context.Context, identity.OwnDevice, string) error }`, "takes the proof beside a context.Context"},
		// What it must let through.
		{"a handler that asks and checks", "internal/docs/handler.go", `func f(w http.ResponseWriter, r *http.Request) { own, ok := httpx.OwnDevice(w, r, errPurge); if !ok { return }; s.Purge(own, "d") }`, ""},
		{"a use-case that takes it", "internal/docs/usecase.go", `func (s *Service) Purge(own identity.OwnDevice, id string) error { ctx := own.Context(); return s.purge(ctx, id) }`, ""},
		{"an interface that names it", "internal/docs/handler.go", `type purger interface { Purge(identity.OwnDevice, string) error }`, ""},
		{"a use-case that only asks the question", "internal/memories/usecase.go", `func f(a identity.Actor) bool { return a.OnOwnDevice() && a.Session }`, ""},
		{"the gateway that read the credential", "server/cmd/main.go", `var a = identity.Actor{Session: true, MCP: true}`, ""},
		{"another type's Session", "internal/pairing/guest_run.go", `var t = harness.Target{Session: s}`, ""},
		{"an actor built where it is attached", "internal/plays/run.go", `func f(ctx context.Context, id string) context.Context { return identity.WithActor(ctx, identity.Actor{ID: id}) }`, ""},
		{"chat's asPerson clearing projects", "internal/chat/usecase.go", `func f(ctx context.Context) context.Context { a, _ := identity.ActorFromCtx(ctx); a.Projects = nil; return identity.WithActor(ctx, a) }`, ""},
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
	rel                     string
	maker, writer, rebinder bool
	mcp, handler            bool
	params                  map[ast.Expr]bool
	found                   []string
}

func (g *ownGuard) flag(what string) { g.found = append(g.found, g.rel+" "+what) }

func (g *ownGuard) imports(file *ast.File) {
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		if strings.HasSuffix(path, "/identity/identitytest") {
			g.flag("imports identitytest outside a test")
		}
		if slices.Contains(guardedImports, path) && spec.Name != nil {
			g.flag("imports " + path + " under the name " + spec.Name.Name + ": the own-device guard reads it by its own name")
		}
	}
}

func (g *ownGuard) selector(x *ast.SelectorExpr) {
	if x.Sel.Name == "OwnDeviceFrom" && !g.maker {
		g.flag("makes an identity.OwnDevice: only httpx.OwnDevice hands one out, to an HTTP handler")
	}
	if named(x, "httpx", "OwnDevice") && g.mcp {
		g.flag("asks for the proof in an MCP adapter: an MCP call is an agent's, so the tool answers the act's refusal")
	}
	if named(x, "httpx", "OwnDevice") && !g.handler && !g.maker {
		g.flag("asks for the proof outside an HTTP handler file: only a handler holds the request it proves")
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

// call refuses re-attaching an actor that was not built where it is attached: a copy whose ID, viewer, grant or
// automation was changed, or one decoded or set by reflection, would pass for whoever it then names.
func (g *ownGuard) call(x *ast.CallExpr) {
	if !named(x.Fun, "identity", "WithActor") || len(x.Args) != 2 || g.rebinder {
		return
	}
	if lit, ok := x.Args[1].(*ast.CompositeLit); ok && named(lit.Type, "identity", "Actor") {
		return
	}
	g.flag("attaches an actor it did not build: identity.WithActor takes an identity.Actor{...} literal written there")
}

// proofParam finds where ft takes the proof, its name, and whether it also takes a context.
func proofParam(ft *ast.FuncType) (at int, name *ast.Ident, ctx bool) {
	at = -1
	i := 0
	for _, p := range ft.Params.List {
		if named(p.Type, "identity", "OwnDevice") && at < 0 {
			at = i
			if len(p.Names) > 0 {
				name = p.Names[0]
			}
		}
		ctx = ctx || named(p.Type, "context", "Context")
		i += max(len(p.Names), 1)
	}
	return at, name, ctx
}

// readsProof reports a body that calls name.Context().
func readsProof(body *ast.BlockStmt, name string) bool {
	read := false
	ast.Inspect(body, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && named(c.Fun, name, "Context") {
			read = true
		}
		return !read
	})
	return read
}

// takes checks a function that takes the proof: first, beside no context of another request, named, and read.
func (g *ownGuard) takes(ft *ast.FuncType, body *ast.BlockStmt) {
	if ft.Params == nil || g.maker {
		return
	}
	at, name, ctx := proofParam(ft)
	if at < 0 {
		return
	}
	if ctx {
		g.flag("takes the proof beside a context.Context: the use-case reads its request from the proof alone")
	}
	if at != 0 {
		g.flag("takes the proof anywhere but first, where every other use-case takes its context")
	}
	switch {
	case body == nil:
	case name == nil || name.Name == "_":
		g.flag("names the proof _: a use-case that takes it reads its request from it with own.Context()")
	case !readsProof(body, name.Name):
		g.flag("never calls " + name.Name + ".Context(): a zero proof only stops a use-case that reads it")
	}
}

func ownDeviceMisuse(file *ast.File, rel string) []string {
	base := filepath.Base(rel)
	g := &ownGuard{rel: rel, maker: slices.Contains(proofMakers, rel), writer: slices.Contains(sessionWriters, rel),
		rebinder: slices.Contains(actorRebinders, rel), mcp: strings.Contains(strings.ToLower(rel), "mcp"),
		handler: strings.Contains(base, "handler"), params: map[ast.Expr]bool{}}
	g.imports(file)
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
		case *ast.CallExpr:
			g.call(x)
		case *ast.FuncDecl:
			g.takes(x.Type, x.Body)
			return x.Body != nil
		case *ast.FuncLit:
			g.takes(x.Type, x.Body)
		case *ast.InterfaceType:
			for _, m := range x.Methods.List {
				if ft, ok := m.Type.(*ast.FuncType); ok {
					g.takes(ft, nil)
				}
			}
		}
		return true
	})
	return g.found
}

// actorWrites finds Session and MCP set in an identity.Actor literal, the elements of a list or map of them included,
// and a literal without field names, which sets them by position.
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
		if actor && !isKV {
			found = append(found, rel+" writes an identity.Actor literal without field names, which sets Session by position")
			break
		}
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
