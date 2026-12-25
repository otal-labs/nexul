package boundaries_test

import (
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

// TestTimes_OneLeftOutWhenUnsetSaysOmitzero: omitempty never leaves a time out, so an unset one goes out as the year 1 and a
// page once read "observed 2055y ago".
func TestTimes_OneLeftOutWhenUnsetSaysOmitzero(t *testing.T) {
	eachGuardedGoFile(t, func(_ string, fset *token.FileSet, file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			field, ok := n.(*ast.Field)
			if !ok || field.Tag == nil || !strings.Contains(field.Tag.Value, ",omitempty") {
				return true
			}
			if sel, ok := field.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Time" {
				t.Errorf("%s: this time is sent as the year 1 when unset: tag it omitzero", fset.Position(field.Pos()))
			}
			return true
		})
	})
}
