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

const internalPrefix = "github.com/otal-labs/nexul/internal/"

// Shared by every domain, or an adapter over all of them, so they import and are imported freely.
var unbounded = []string{"platform", "mcp", "eventcatalog"}

// The cross-domain imports that existed when this guard landed. Domains talk through the EventBus
// (ADR 0013); a new edge is a design decision, made here on purpose, never by a quiet import.
var allowed = []string{
	"agent -> chat",
	"agent -> harness",
	"agent -> pairing",
	"chat -> harness",
	"memories -> docs",
	"pairing -> harness",
	"plays -> agent",
	"plays -> harness",
	"presence -> harness",
	"presence -> pairing",
	"runner -> t3rpc",
	"t3client -> harness",
	"t3client -> t3rpc",
	"t3clientv2 -> harness",
	"t3clientv2 -> t3rpc",
	"t3rpc -> harness",
	"tickets -> docs",
	"voice -> livekit",
}

func domainOf(importPath string) string {
	rest, ok := strings.CutPrefix(importPath, internalPrefix)
	if !ok {
		return ""
	}
	domain, _, _ := strings.Cut(rest, "/")
	return domain
}

func TestDomains_ImportNoOtherDomainBeyondTheAllowedEdges(t *testing.T) {
	// Parsed here rather than through go list, so the test cache sees every file it read.
	root := filepath.Join("..", "..")
	var unexpected []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		src, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		if slices.Contains(unbounded, src) {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			imp := strings.Trim(spec.Path.Value, `"`)
			dst := domainOf(imp)
			if dst == "" || dst == src || slices.Contains(unbounded, dst) {
				continue
			}
			edge := src + " -> " + dst
			if !slices.Contains(allowed, edge) {
				unexpected = append(unexpected, rel+" imports "+imp+" ("+edge+")")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	if len(unexpected) > 0 {
		t.Fatalf("a domain imports another domain; publish an event instead, or add the edge here with a reason:\n%s", strings.Join(unexpected, "\n"))
	}
}

// TestOwnDevice_IsMadeOnlyByAnHTTPAdapter: an MCP call is an agent's even on a session's bearer, so no MCP adapter asks
// for the proof a consent use-case takes, and the helper that panics instead of refusing stays in tests (ADR 0309).
func TestOwnDevice_IsMadeOnlyByAnHTTPAdapter(t *testing.T) {
	root := filepath.Join("..", "..")
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
		words := strings.FieldsFunc(strings.TrimSuffix(filepath.Base(rel), ".go"), func(r rune) bool { return r == '_' })
		mcp := strings.HasPrefix(rel, "mcp/") || slices.Contains(words, "mcp")
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		found = append(found, ownDeviceMisuse(file, rel, mcp)...)
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	if len(found) > 0 {
		t.Fatalf("a person's decision is proved by the HTTP adapter alone; an MCP tool answers the act's refusal instead:\n%s", strings.Join(found, "\n"))
	}
}

func ownDeviceMisuse(file *ast.File, rel string, mcp bool) []string {
	var found []string
	for _, spec := range file.Imports {
		if strings.HasSuffix(strings.Trim(spec.Path.Value, `"`), "/identity/identitytest") {
			found = append(found, rel+" imports identitytest outside a test")
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !mcp {
			return true
		}
		pkg, _ := sel.X.(*ast.Ident)
		if sel.Sel.Name == "OwnDeviceFrom" || (pkg != nil && pkg.Name == "httpx" && sel.Sel.Name == "OwnDevice") {
			found = append(found, rel+" makes an identity.OwnDevice in an MCP adapter")
		}
		return true
	})
	return found
}
