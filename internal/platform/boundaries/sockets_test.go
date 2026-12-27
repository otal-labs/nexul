package boundaries_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// programSockets are the sockets no person's sign-in opens, by "path:Func", each with the credential that admits it and
// what ends it once that credential is gone; a reverse proxy counts, since it carries an upgrade through.
var programSockets = map[string]string{
	"internal/automations/dialin.go:DialinHandler.ServeHTTP": "an automation's own token; Disconnect ends it when the token is revoked or rotated, or the automation stops",
	"internal/platform/opensocket/opensocket.go:Accept":      "the one door every person's socket opens through",
	"internal/runner/handler.go:Handler.ServeHTTP":           "a runner's own credential; removing or revoking the runner closes its connection",
	"server/cmd/logs_proxy.go:logsProxy":                     "OpenObserve's own sign-in, not Nexul's: OpenObserve admits each request and decides how long it lasts",
	"internal/runner/streams.go:Handler.ServeStream":         "a runner's own credential, for a stream its server asked it to open; it ends with the runner's connection",
}

// TestSockets_EveryPersonsSocketOpensThroughOpensocket: a socket upgraded anywhere else is asked nothing after it opens,
// so whoever loses what it shows keeps it for as long as the tab is open (ADR 0331).
func TestSockets_EveryPersonsSocketOpensThroughOpensocket(t *testing.T) {
	found := map[string]bool{}
	var unlisted []string
	eachGuardedGoFile(t, func(rel string, fset *token.FileSet, file *ast.File) {
		for _, key := range upgradeSites(file, rel) {
			if _, ok := programSockets[key]; !ok && !found[key] {
				unlisted = append(unlisted, key)
			}
			found[key] = true
		}
	})
	slices.Sort(unlisted)
	if len(unlisted) > 0 {
		t.Errorf("these upgrade a request to a socket by themselves: open a person's through opensocket.Accept with the check it stays open under; a program's own credential goes in programSockets with what ends it:\n%s", strings.Join(unlisted, "\n"))
	}
	for key := range programSockets {
		if !found[key] {
			t.Errorf("programSockets lists %s, which upgrades nothing any more: delete it", key)
		}
	}
}

// upgradeSites is every function of file that takes a connection over: websocket.Accept, a Hijack of its own, or a
// reverse proxy, which hands an upgrade on.
func upgradeSites(file *ast.File, rel string) []string {
	var keys []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, _ := sel.X.(*ast.Ident)
			if sel.Sel.Name == "Accept" && pkg != nil && pkg.Name == "websocket" || strings.Contains(sel.Sel.Name, "ReverseProxy") && pkg != nil && pkg.Name == "httputil" || sel.Sel.Name == "Hijack" && fn.Name.Name != "Hijack" {
				keys = append(keys, rel+":"+funcKey(fn))
			}
			return true
		})
	}
	return keys
}

func TestSocketsGuard_FlagsEachWayToTakeAConnection(t *testing.T) {
	for src, flag := range map[string]bool{
		`func f() { _, _ = websocket.Accept(w, r, nil) }`:                                                 true,
		`func f() { accept := websocket.Accept; _ = accept }`:                                             true,
		`func f() { _, _, _ = http.NewResponseController(w).Hijack() }`:                                   true,
		`func f() http.Handler { return &httputil.ReverseProxy{} }`:                                       true,
		`func f() http.Handler { return httputil.NewSingleHostReverseProxy(u) }`:                          true,
		`func f() { _, _ = opensocket.Accept(w, r, may) }`:                                                false,
		`func (o *observed) Hijack() { _, _, _ = http.NewResponseController(o.ResponseWriter).Hijack() }`: false,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "p.go", "package p\n"+src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(upgradeSites(file, "p.go")) > 0; got != flag {
			t.Errorf("%s: flagged %v, want %v", src, got, flag)
		}
	}
}

func funcKey(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	typ := fd.Recv.List[0].Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	switch r := typ.(type) {
	case *ast.IndexExpr:
		typ = r.X
	case *ast.IndexListExpr:
		typ = r.X
	}
	if id, ok := typ.(*ast.Ident); ok {
		return id.Name + "." + fd.Name.Name
	}
	return fd.Name.Name
}
