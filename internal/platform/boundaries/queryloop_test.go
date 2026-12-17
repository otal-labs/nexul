package boundaries_test

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const (
	module       = "github.com/otal-labs/nexul/"
	queryLoopsTx = "testdata/queryloops.txt"
)

// readName is how a repository read is named, in sqlc's queries and in every domain's repo interface.
var readName = regexp.MustCompile(`^(Get|List|Count|Select|Find|Load)([A-Z0-9_]|$)`)

// sqlRead is a hand-written statement that returns rows, on a pool, a connection, a transaction or a prepared statement.
var sqlRead = regexp.MustCompile(`^Query(Row)?(Context)?$`)

// A read per loop iteration costs a statement per row, the N+1 that #1857 (266 statements to 27) and #1858 (124 to 40)
// took out by hand. Each function's count is held at its baseline in testdata/queryloops.txt: it may only go down.
func TestQueryLoops_NoNewReadPerLoopIteration(t *testing.T) {
	found := readsInLoops(t)
	baseline := queryLoopBaseline(t)
	var problems []string
	for _, key := range slices.Sorted(maps.Keys(found)) {
		sites := found[key]
		allowed, listed := baseline[key]
		if len(sites) > allowed.count {
			problems = append(problems, fmt.Sprintf("%s reads the database inside a loop %d times (%s allows %d), at %s: read the rows in one query before the loop (an IN (sqlc.slice) query or a join), or, when the loop runs over a fixed small set, list it in %s with why",
				key, len(sites), queryLoopsTx, allowed.count, strings.Join(sites, ", "), queryLoopsTx))
			continue
		}
		if listed && len(sites) < allowed.count {
			problems = append(problems, fmt.Sprintf("%s now reads inside a loop %d times, below its baseline %d: lower its line in %s to\n%s %d # %s",
				key, len(sites), allowed.count, queryLoopsTx, key, len(sites), allowed.why))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(baseline)) {
		if _, ok := found[key]; !ok {
			problems = append(problems, fmt.Sprintf("%s no longer reads inside a loop: drop its line from %s", key, queryLoopsTx))
		}
	}
	if len(problems) > 0 {
		t.Fatalf("a read per loop iteration (AGENTS.md, fast by default):\n%s", strings.Join(problems, "\n"))
	}
}

// readsInLoops loads every package that can hold a repository call and returns, per "path:Func", where each read
// inside a loop body is.
func readsInLoops(t *testing.T) map[string][]string {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo, Dir: repo}
	// A prebuilt test binary runs whichever go is on PATH; export data from a newer go is unreadable to this one's type checker.
	if v := strings.Fields(runtime.Version())[0]; strings.HasPrefix(v, "go") {
		cfg.Env = append(os.Environ(), "GOTOOLCHAIN="+v)
	}
	pkgs, err := packages.Load(cfg, "./internal/...", "./ee/...", "./server/...")
	if err != nil {
		t.Fatal(err)
	}
	if packages.PrintErrors(pkgs) > 0 {
		t.Fatal("the module must type-check")
	}
	found := map[string][]string{}
	for _, p := range pkgs {
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				pos := p.Fset.Position(fd.Pos())
				rel, err := filepath.Rel(repo, pos.Filename)
				if err != nil {
					t.Fatal(err)
				}
				key := filepath.ToSlash(rel) + ":" + funcKey(fd)
				walkLoops(fd.Body, false, func(call *ast.CallExpr) {
					if isRepoRead(p.TypesInfo, call) {
						found[key] = append(found[key], strconv.Itoa(p.Fset.Position(call.Pos()).Line))
					}
				})
			}
		}
	}
	return found
}

// walkLoops calls visit on every call inside a for or range body; a function literal is a body of its own, run when
// called, so a loop that only builds one does not count its calls.
func walkLoops(n ast.Node, inLoop bool, visit func(*ast.CallExpr)) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			walkLoops(n.Body, false, visit)
			return false
		case *ast.ForStmt:
			for _, part := range []ast.Node{n.Init, n.Cond, n.Post} {
				if part != nil {
					walkLoops(part, inLoop, visit)
				}
			}
			walkLoops(n.Body, true, visit)
			return false
		case *ast.RangeStmt:
			walkLoops(n.X, inLoop, visit)
			walkLoops(n.Body, true, visit)
			return false
		case *ast.CallExpr:
			if inLoop {
				visit(n)
			}
		}
		return true
	})
}

// isRepoRead is a database/sql query, or a read-named method of sqlc's Queries, of a storage type, or of an interface a domain package declares.
func isRepoRead(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	selection := info.Selections[sel]
	if selection == nil || selection.Kind() != types.MethodVal {
		return false
	}
	fn := selection.Obj().(*types.Func).Origin()
	if fn.Pkg() == nil {
		return false
	}
	path := fn.Pkg().Path()
	if path == "database/sql" {
		return sqlRead.MatchString(fn.Name())
	}
	if !readName.MatchString(fn.Name()) {
		return false
	}
	if types.IsInterface(fn.Signature().Recv().Type()) {
		return strings.HasPrefix(path, module+"internal/") && !strings.HasPrefix(path, module+"internal/platform/") ||
			strings.HasPrefix(path, module+"ee/")
	}
	return path == module+"internal/platform/storage" || path == module+"internal/platform/storage/sqlcgen"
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

type queryLoopEntry struct {
	count int
	why   string
}

// queryLoopBaseline reads testdata/queryloops.txt: "path:Func count # why" a line, the why required.
func queryLoopBaseline(t *testing.T) map[string]queryLoopEntry {
	t.Helper()
	data, err := os.ReadFile(queryLoopsTx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]queryLoopEntry{}
	for i, raw := range strings.Split(string(data), "\n") {
		n := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		entry, why, _ := strings.Cut(line, "#")
		fields := strings.Fields(entry)
		why = strings.TrimSpace(why)
		if len(fields) != 2 || why == "" {
			t.Fatalf("%s:%d: want \"path:Func count # why\", got %q", queryLoopsTx, n, line)
		}
		count, err := strconv.Atoi(fields[1])
		if err != nil || count < 1 {
			t.Fatalf("%s:%d: the count must be a positive number, got %q", queryLoopsTx, n, fields[1])
		}
		if _, dup := out[fields[0]]; dup {
			t.Fatalf("%s:%d: %s is listed twice", queryLoopsTx, n, fields[0])
		}
		out[fields[0]] = queryLoopEntry{count, why}
	}
	return out
}
