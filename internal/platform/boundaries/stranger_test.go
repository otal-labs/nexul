package boundaries_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// strangerFields are the fields whose value says who wrote a text: a message's author kind and via, a ticket's reporter.
var strangerFields = map[string]bool{"AuthorKind": true, "Via": true, "ReporterKind": true}

// strangerValues are the values that mark a text no member wrote, as literals and as the constants that name them.
var strangerValues = map[string]bool{
	`"email"`: true, `"external"`: true, `"bot"`: true, `"ask"`: true, `"ask_reply"`: true, `"form"`: true, `"public"`: true,
	"ViaEmail": true, "ViaAsk": true, "ViaAskReply": true, "AuthorExternal": true, "AuthorBot": true,
	"ReporterKindEmail": true, "ReporterKindForm": true, "ReporterKindPublic": true, "mailVia": true, "askVia": true, "askReplyVia": true,
}

// strangerSQL is a query fragment that compares a reporter kind, an author kind or a via to a stranger's value.
var strangerSQL = regexp.MustCompile(`(reporter_kind|author_kind|\bvia)\s*(=|<>|!=|IN|NOT IN)\s*\(?\s*'(email|external|bot|ask|ask_reply|form|public|user)'`)

// strangerDeciders are the two predicates that decide a member did not write a text (ADR 0262, ADR 0302), and the
// places that only label or route a text the predicates already marked, each with why it is not a third copy.
var strangerDeciders = map[string]string{
	"platform/fence/fence.go:StrangerMessage":            "the message predicate",
	"platform/fence/fence.go:MessageText":                "picks the fence for a text StrangerMessage marked",
	"platform/storage/tickets_repo.go:strangerBase":      "the ticket predicate",
	"agent/pipeline.go:contextMessages":                  "routes asks and relays into the agent's history; fencing is StrangerMessage's",
	"agent/pipeline.go:contextMessage":                   "labels the author; fencing is StrangerMessage's",
	"chat/mcp.go:toMessageResult":                        "says whose agent wrote an ask's reply, for its fence",
	"chat/message_usecase.go:botVia":                     "names the via a bot's post is stored with",
	"agent/pipeline.go:askedKind":                        "says whose agent wrote an ask's reply, for its fence",
	"chat/ticket_source.go:ByBot":                        "names what a crash report may be linked to; the mark is strangerWrote's",
	"chat/message_usecase.go:EditMessage":                "keeps a copied-in message's edit mentioning nobody, as its post did",
	"workspace/events.go:HandleAgentAsked":               "tells the member an ask waits on them",
	"platform/storage/ticket_merges_repo.go:mergeFields": "moves a mailed duplicate's sender for replies; the mark is strangerWrote's",
	"tickets/message.go:messageText":                     "takes a mailed post's text out of the fence mail is stored in, to name its ticket",
	"server/cmd/wire_agent.go:Get":                       "words the fence of a ticket StrangerWrote marked",
	"server/cmd/wire_issue_sync.go:author":               "keeps GitHub from changing a message that did not come from it",
}

// TestStranger_OnlyThePredicatesDecideWhoWroteAText walks every Go file outside tests: a comparison of an author kind,
// a via or a reporter kind with a stranger's value, in code or in a query, sits only in a listed function.
func TestStranger_OnlyThePredicatesDecideWhoWroteAText(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	found := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return goFileComparisons(root, path, err, found)
		}
		if path != root && (d.Name() == "node_modules" || d.Name() == "sqlcgen" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, at := range found {
		if _, listed := strangerDeciders[key]; !listed {
			t.Errorf("%s (%s) decides who wrote a text by comparing a kind or via; ask the predicate (fence.StrangerMessage or ListStrangerWrittenTickets) instead", key, at)
		}
	}
	for key := range strangerDeciders {
		if _, ok := found[key]; !ok {
			t.Errorf("%s is listed but compares no kind or via any more; drop it", key)
		}
	}
}

// goFileComparisons adds each top-level declaration of a non-test Go file that compares a stranger field, by
// "path:name", to found.
func goFileComparisons(root, path string, err error, found map[string]string) error {
	if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
		return err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, path) //nolint:errcheck // WalkDir yields only paths under root
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "internal/")
	for _, decl := range f.Decls {
		var at token.Pos
		ast.Inspect(decl, func(n ast.Node) bool {
			if at == token.NoPos && comparesStranger(n) {
				at = n.Pos()
			}
			return at == token.NoPos
		})
		if at != token.NoPos {
			found[rel+":"+declName(decl)] = fset.Position(at).String()
		}
	}
	return nil
}

func declName(decl ast.Decl) string {
	if fn, ok := decl.(*ast.FuncDecl); ok {
		return fn.Name.Name
	}
	for _, spec := range decl.(*ast.GenDecl).Specs {
		if v, ok := spec.(*ast.ValueSpec); ok && len(v.Names) > 0 {
			return v.Names[0].Name
		}
	}
	return ""
}

// comparesStranger is a comparison, a switch or a query string that tests a stranger field against a stranger's value.
func comparesStranger(n ast.Node) bool {
	switch e := n.(type) {
	case *ast.BinaryExpr:
		return (e.Op == token.EQL || e.Op == token.NEQ) && (field(e.X) && value(e.Y) || field(e.Y) && value(e.X))
	case *ast.SwitchStmt:
		return e.Tag != nil && field(e.Tag) && switchesOnStranger(e)
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		return err == nil && e.Kind == token.STRING && strangerSQL.MatchString(s)
	}
	return false
}

func field(e ast.Expr) bool {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name == "via" || id.Name == "authorKind" || id.Name == "reporterKind"
	}
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if sel.Sel.Name == "Kind" {
		inner, ok := sel.X.(*ast.SelectorExpr)
		return ok && inner.Sel.Name == "Reporter"
	}
	return strangerFields[sel.Sel.Name]
}

func value(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.BasicLit:
		return strangerValues[v.Value]
	case *ast.Ident:
		return strangerValues[v.Name]
	case *ast.SelectorExpr:
		return strangerValues[v.Sel.Name]
	}
	return false
}

func switchesOnStranger(s *ast.SwitchStmt) bool {
	for _, stmt := range s.Body.List {
		for _, e := range stmt.(*ast.CaseClause).List {
			if value(e) {
				return true
			}
		}
	}
	return false
}
