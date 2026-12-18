package boundaries_test

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"slices"
	"strings"
	"testing"
)

// goHelper is the one file that may write a go statement: logging.Go and logging.Loop recover what they start.
const goHelper = "internal/platform/logging/goroutine.go"

// An unrecovered panic on any goroutine ends the whole server, so every goroutine starts through logging.Go or
// logging.Loop, or runs a function that opens by deferring a recover: logging.Recover, a function of the same
// package that calls recover, or a literal that does. A WaitGroup's Go and a timer's AfterFunc are held to the same.
func TestGoroutines_EveryOneRecoversAPanic(t *testing.T) {
	type parsed struct {
		fset *token.FileSet
		file *ast.File
	}
	pkgs := map[string]map[string]parsed{}
	eachGuardedGoFile(t, func(rel string, fset *token.FileSet, file *ast.File) {
		dir := path.Dir(rel)
		if pkgs[dir] == nil {
			pkgs[dir] = map[string]parsed{}
		}
		pkgs[dir][rel] = parsed{fset, file}
	})
	var bare []string
	for _, files := range pkgs {
		asts := map[string]*ast.File{}
		for rel, f := range files {
			asts[rel] = f.file
		}
		p := newPackage(asts)
		for rel, f := range files {
			if rel == goHelper {
				continue
			}
			for _, n := range p.unrecoveredStarts(f.file) {
				bare = append(bare, fmt.Sprintf("%s:%d", rel, f.fset.Position(n.Pos()).Line))
			}
		}
	}
	slices.Sort(bare)
	if len(bare) > 0 {
		t.Errorf("start these through logging.Go or logging.Loop, or defer logging.Recover first in what they run:\n%s", strings.Join(bare, "\n"))
	}
}

// pkg knows, by name, a package's functions that call recover and those whose first statement defers one of them.
type pkg struct {
	recoverers, guarded map[string]bool
}

func newPackage(files map[string]*ast.File) pkg {
	p := pkg{recoverers: map[string]bool{"Recover": true}, guarded: map[string]bool{}}
	var decls []*ast.FuncDecl
	for _, file := range files {
		for _, d := range file.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				decls = append(decls, fd)
				if callsRecover(fd.Body) {
					p.recoverers[fd.Name.Name] = true
				}
			}
		}
	}
	for _, fd := range decls {
		if p.defersRecoverFirst(fd.Body) {
			p.guarded[fd.Name.Name] = true
		}
	}
	return p
}

// callsRecover reports a recover call in body itself, not in a literal inside it, where it would recover nothing.
func callsRecover(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "recover" {
				found = true
			}
		}
		return !found
	})
	return found
}

// defersRecoverFirst reports a recovering defer among the defers body opens with, before anything that could panic.
func (p pkg) defersRecoverFirst(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	for _, stmt := range body.List {
		d, ok := stmt.(*ast.DeferStmt)
		if !ok {
			return false
		}
		if lit, ok := d.Call.Fun.(*ast.FuncLit); ok && callsRecover(lit.Body) {
			return true
		}
		if p.recoverers[funcName(d.Call.Fun)] {
			return true
		}
	}
	return false
}

// runsGuarded reports whether fn, a literal or a function named in this package, defers a recover first.
func (p pkg) runsGuarded(fn ast.Expr) bool {
	if lit, ok := fn.(*ast.FuncLit); ok {
		return p.defersRecoverFirst(lit.Body)
	}
	return p.guarded[funcName(fn)]
}

func funcName(fn ast.Expr) string {
	switch f := fn.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// unrecoveredStarts finds each go statement, x.Go(f) and time.AfterFunc(d, f) whose function is not guarded.
func (p pkg) unrecoveredStarts(file *ast.File) []ast.Node {
	var out []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GoStmt:
			if !p.runsGuarded(n.Call.Fun) {
				out = append(out, n)
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || len(n.Args) == 0 || (sel.Sel.Name != "Go" && sel.Sel.Name != "AfterFunc") {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "logging" {
				return true
			}
			if !p.runsGuarded(n.Args[len(n.Args)-1]) {
				out = append(out, n)
			}
		}
		return true
	})
	return out
}
