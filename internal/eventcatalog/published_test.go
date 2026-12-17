package eventcatalog

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/otal-labs/nexul/"

// goFile is one parsed non-test Go file with the directory it sits in, relative to the repository root.
type goFile struct {
	dir  string
	file *ast.File
}

// TestPublished_EveryTopicAnEventCarriesIsDeclared walks every non-test Go file for an event built with a Topic, as a
// literal or a constant: each must be a declared topic, which is what gives it a schema (make event-schemas), an
// automation audience and a live rule, so nothing is published that no contract or audience rule covers.
func TestPublished_EveryTopicAnEventCarriesIsDeclared(t *testing.T) {
	root := filepath.Join("..", "..")
	files := parseRepo(t, root)
	consts := stringConstants(files)
	declared := AllTopics()
	seen := 0
	for _, f := range files {
		imports := importDirs(f.file)
		ast.Inspect(f.file, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			if key, isIdent := kv.Key.(*ast.Ident); !isIdent || key.Name != "Topic" {
				return true
			}
			topic, resolved := resolve(kv.Value, f.dir, imports, consts)
			if !resolved {
				return true
			}
			seen++
			if !slices.Contains(declared, topic) {
				t.Errorf("%s builds an event on %q, which no domain's Topics() declares: declare it, then make event-schemas", f.dir, topic)
			}
			return true
		})
	}
	if seen < 100 {
		t.Fatalf("the walk resolved only %d published topics", seen)
	}
}

func parseRepo(t *testing.T, root string) []goFile {
	t.Helper()
	var out []goFile
	for _, top := range []string{"internal", "ee", "server"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, filepath.Dir(path)) //nolint:errcheck // WalkDir yields only paths under root
			out = append(out, goFile{dir: filepath.ToSlash(rel), file: f})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// stringConstants maps "dir.Name" to every string constant's value.
func stringConstants(files []goFile) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		for _, decl := range f.file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				v := spec.(*ast.ValueSpec)
				for i, name := range v.Names {
					if i < len(v.Values) {
						if lit, ok := v.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							out[f.dir+"."+name.Name], _ = strconv.Unquote(lit.Value) //nolint:errcheck // the parser hands over only valid string literals
						}
					}
				}
			}
		}
	}
	return out
}

// importDirs maps each of a file's repository imports, by the name it is used under, to its directory.
func importDirs(f *ast.File) map[string]string {
	out := map[string]string{}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value) //nolint:errcheck // the parser hands over only valid string literals
		dir, ok := strings.CutPrefix(path, module)
		if !ok {
			continue
		}
		name := filepath.Base(dir)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = dir
	}
	return out
}

func resolve(e ast.Expr, dir string, imports, consts map[string]string) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(v.Value)
		return s, err == nil && v.Kind == token.STRING
	case *ast.Ident:
		s, ok := consts[dir+"."+v.Name]
		return s, ok
	case *ast.SelectorExpr:
		pkg, ok := v.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		s, ok := consts[imports[pkg.Name]+"."+v.Sel.Name]
		return s, ok
	}
	return "", false
}
