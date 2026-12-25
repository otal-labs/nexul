package boundaries_test

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// toldFaults are the functions that answer any failed call with one class of refusal, by "path:Func", each with why nobody
// is told something false by it (practices/go.md, Error handling).
var toldFaults = map[string]string{
	"internal/attachments/trace.go:Service.TraceName":  "reads bytes already in hand, so its only failure is a file that is no trace",
	"internal/docs/mirror.go:Service.SaveMirror":       "asks the git host whether Nexul may push: the answer names what to grant, and saving again asks again",
	"internal/searchindex/usecase.go:Service.try":      "a person's try of a key: the answer says the key could not be read, whatever kept it from being",
	"internal/tickets/claims.go:Service.claimConflict": "the write was refused already; the read only adds who holds the ticket",
	"internal/transcripts/speech.go:Service.trySpeech": "a person's try of a key: the answer says the key could not be read, whatever kept it from being",
}

// refusals are the classes that tell a caller how things stand, so a fault told as one is a lie: a thing is gone, a
// sign-in is over, or a field is wrong.
var refusals = []string{"ErrNotFound", "ErrUnauthorized", "ErrForbidden", "ErrConflict", "ErrInvalid"}

// TestFaults_NoFailedCallIsToldAsARefusal: a database that could not be read once signed everybody out and called passkeys
// missing. Tell the expected error apart (errors.Is) and return any other.
func TestFaults_NoFailedCallIsToldAsARefusal(t *testing.T) {
	found := map[string]string{}
	eachGuardedGoFile(t, func(rel string, fset *token.FileSet, file *ast.File) {
		for key, at := range toldFaultSites(fset, file, rel) {
			found[key] = cmp.Or(found[key], at)
		}
	})
	var unlisted, stale []string
	for key, at := range found {
		if _, ok := toldFaults[key]; !ok {
			unlisted = append(unlisted, key+" ("+at+")")
		}
	}
	for key := range toldFaults {
		if _, ok := found[key]; !ok {
			stale = append(stale, key)
		}
	}
	slices.Sort(unlisted)
	slices.Sort(stale)
	if len(unlisted) > 0 {
		t.Errorf("these answer any error of a call as a refusal, a database fault too: answer it only for the error that means it, such as errors.Is(err, apperrs.ErrNotFound) or permissions.Refused(err), and return the rest:\n%s", strings.Join(unlisted, "\n"))
	}
	if len(stale) > 0 {
		t.Errorf("toldFaults lists what tells no fault as a refusal any more: delete these entries:\n%s", strings.Join(stale, "\n"))
	}
}

// TestToldFaultGuard_FlagsEachShape runs the guard over source it must flag and source it must let through.
func TestToldFaultGuard_FlagsEachShape(t *testing.T) {
	const missing = `return fmt.Errorf("%w: doc", apperrs.ErrNotFound)`
	for _, tc := range []struct {
		name, body string
		flag       bool
	}{
		{"any error is missing", `d, err := s.repo.Get(ctx, id); if err != nil { ` + missing + ` }`, true},
		{"beside another condition", `d, err := s.repo.Get(ctx, id); if err != nil || d.Off { ` + missing + ` }`, true},
		{"in the if itself", `if _, err := s.repo.Get(ctx, id); err != nil { ` + missing + ` }`, true},
		{"on a request's context", `err := s.Check(r.Context()); if err != nil { return apperrs.ErrUnauthorized }`, true},
		{"in a loop", `for { err := s.Check(ctx); if err != nil { ` + missing + ` } }`, true},
		{"told apart before", `d, err := s.repo.Get(ctx, id); if err != nil && !errors.Is(err, apperrs.ErrNotFound) { return err }; if err != nil { ` + missing + ` }`, false},
		{"told apart in the condition", `err := s.Check(ctx); if errors.Is(err, sql.ErrNoRows) { ` + missing + ` }`, false},
		{"carries the error", `err := s.Check(ctx); if err != nil { return fmt.Errorf("%w: %w", apperrs.ErrInvalid, err) }`, false},
		{"a value that does not parse", `n, err := strconv.Atoi(raw); if err != nil { return apperrs.ErrInvalid }`, false},
		{"an address that is none", `req, err := http.NewRequestWithContext(ctx, "GET", raw, nil); if err != nil { return apperrs.ErrInvalid }`, false},
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "p.go", "package p\nfunc f() error {"+tc.body+"}", 0)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := len(toldFaultSites(fset, file, "p.go")) > 0; got != tc.flag {
			t.Errorf("%s: flagged %v, want %v", tc.name, got, tc.flag)
		}
	}
}

// toldFaultSites finds each "err != nil" branch that returns a refusal without the error, when the error is that of a call
// on a context, one that can fail for reasons of its own, and nothing told it apart since.
func toldFaultSites(fset *token.FileSet, file *ast.File, rel string) map[string]string {
	sites := map[string]string{}
	for name, decl := range siteDecls(file) {
		ast.Inspect(decl, func(n ast.Node) bool {
			stmts := stmtsOf(n)
			for i, stmt := range stmts {
				branch, ok := stmt.(*ast.IfStmt)
				if !ok {
					continue
				}
				failed := notNil(branch.Cond)
				if failed == "" || mentions(branch.Body, failed) || !returnsRefusal(branch.Body) || !fromContextCall(branch.Init, stmts[:i], failed) {
					continue
				}
				sites[rel+":"+name] = fmt.Sprintf("line %d", fset.Position(branch.Pos()).Line)
			}
			return true
		})
	}
	return sites
}

func stmtsOf(n ast.Node) []ast.Stmt {
	switch b := n.(type) {
	case *ast.BlockStmt:
		return b.List
	case *ast.CaseClause:
		return b.Body
	case *ast.CommClause:
		return b.Body
	}
	return nil
}

// notNil is the error cond finds not nil, "" when it finds none or also asks which error it is.
func notNil(cond ast.Expr) string {
	failed := ""
	ast.Inspect(cond, func(n ast.Node) bool {
		b, ok := n.(*ast.BinaryExpr)
		if !ok || b.Op != token.NEQ {
			return true
		}
		x, isIdent := b.X.(*ast.Ident)
		y, isNil := b.Y.(*ast.Ident)
		if isIdent && isNil && y.Name == "nil" && strings.HasSuffix(strings.ToLower(x.Name), "err") {
			failed = x.Name
		}
		return true
	})
	uses := 0
	ast.Inspect(cond, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == failed {
			uses++
		}
		return true
	})
	if uses != 1 {
		return ""
	}
	return failed
}

func mentions(n ast.Node, name string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		found = found || ok && id.Name == name
		return !found
	})
	return found
}

func returnsRefusal(body *ast.BlockStmt) bool {
	found := false
	for _, stmt := range body.List {
		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok {
			continue
		}
		ast.Inspect(ret, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			found = found || ok && slices.ContainsFunc(refusals, func(class string) bool { return named(e, "apperrs", class) || named(e, "apperrors", class) })
			return !found
		})
	}
	return found
}

// fromContextCall is whether failed was last set, by init or the nearest of before to mention it, from a call on a context.
func fromContextCall(init ast.Stmt, before []ast.Stmt, failed string) bool {
	if init != nil {
		before = append(slices.Clone(before), init)
	}
	for _, stmt := range slices.Backward(before) {
		if !mentions(stmt, failed) {
			continue
		}
		set, ok := stmt.(*ast.AssignStmt)
		if !ok || !slices.ContainsFunc(set.Lhs, func(e ast.Expr) bool { return mentions(e, failed) }) {
			return false
		}
		return slices.ContainsFunc(set.Rhs, onContext)
	}
	return false
}

func onContext(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || named(call.Fun, "http", "NewRequestWithContext") {
		return false
	}
	return slices.ContainsFunc(call.Args, func(arg ast.Expr) bool {
		if id, ok := arg.(*ast.Ident); ok {
			return id.Name == "ctx"
		}
		c, ok := arg.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "Context"
	})
}
