package boundaries_test

import (
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

// TestUserID_IsReadOnlyByHandlers: identity.UserID is set by requireUserID around some HTTP routes and never over MCP, so
// a use-case or an adapter that reads it takes a person's call for the server's own and skips their check.
func TestUserID_IsReadOnlyByHandlers(t *testing.T) {
	read := 0
	eachGuardedGoFile(t, func(rel string, fset *token.FileSet, file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "UserID" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "identity" {
				return true
			}
			read++
			if !strings.HasSuffix(rel, "handler.go") {
				t.Errorf("%s:%d reads identity.UserID outside a handler: use identity.ActorFromCtx", rel, fset.Position(sel.Pos()).Line)
			}
			return true
		})
	})
	if read == 0 {
		t.Error("nothing reads identity.UserID any more: delete this guard")
	}
}
