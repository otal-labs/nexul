package boundaries_test

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// byStackName are the statements that find rows by a stack's name alone, each with why the wrong stack's row does no harm.
var byStackName = map[string]string{
	"ListStacksByName":           "returns every match, and its one caller refuses to pick between several",
	"ListDeploysByService":       "a filter over deploy history: each row is then checked and shown as its own stack's",
	"ListExposuresByServiceName": "the by-name route lists every hostname under the name; nothing acts on the answer",
}

// nameTables are the tables whose rows carry a stack's name, and the columns that hold it.
var nameTables = map[string]string{"stacks": "name|slug", "deploys": "service", "dns_exposures": "service"}

// TestStackNames_NoStatementFindsAStackByNameAlone: a stack's name is unique on one machine only, so a statement that
// matches it without the machine hands one stack another's environment, hostname or history.
func TestStackNames_NoStatementFindsAStackByNameAlone(t *testing.T) {
	found := map[string]bool{}
	files, err := filepath.Glob(filepath.Join("..", "storage", "queries", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no query files: %v", err)
	}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range strings.Split(string(text), "-- name: ")[1:] {
			if matchesStackNameAlone(q) {
				found[strings.Fields(q)[0]] = true
			}
		}
	}
	eachGuardedGoFile(t, func(rel string, fset *token.FileSet, file *ast.File) {
		if strings.Contains(rel, "/sqlcgen/") {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING && matchesStackNameAlone(lit.Value) {
				found[rel+":"+strconv.Itoa(fset.Position(lit.Pos()).Line)] = true
			}
			return true
		})
	})
	for key := range found {
		if _, ok := byStackName[key]; !ok {
			t.Errorf("%s finds a stack by its name alone, which another machine's stack may share: use the stack's id, or its slug with its machine", key)
		}
	}
	for key := range byStackName {
		if !found[key] {
			t.Errorf("byStackName lists %s, which no longer matches a name alone: delete the entry", key)
		}
	}
}

func matchesStackNameAlone(sql string) bool {
	if regexp.MustCompile(`(?i)\bmachine\s*=`).MatchString(sql) {
		return false
	}
	for table, columns := range nameTables {
		aliases := []string{""}
		for _, m := range regexp.MustCompile(`(?i)\b(?:from|join|update)\s+`+table+`\b(?:\s+(?:as\s+)?([a-z]\w*))?`).FindAllStringSubmatch(sql, -1) {
			aliases = append(aliases, table+`\.`, regexp.QuoteMeta(m[1])+`\.`)
		}
		if len(aliases) == 1 {
			continue
		}
		slices.Sort(aliases)
		_, where, _ := strings.Cut(regexp.MustCompile(`(?i)\b(where|on)\b`).ReplaceAllString(sql, "\x00"), "\x00")
		if regexp.MustCompile(`(?i)(?:^|[\s(])(?:` + strings.Join(aliases, "|") + `)(?:` + columns + `)\s*(?:=|in\b)`).MatchString(where) {
			return true
		}
	}
	return false
}

// TestStackNameGuard_TellsANameAloneFromANameOnItsMachine runs the guard over statements it must flag and must let through.
func TestStackNameGuard_TellsANameAloneFromANameOnItsMachine(t *testing.T) {
	for sql, want := range map[string]bool{
		"SELECT * FROM stacks WHERE name = ?":                                             true,
		"SELECT * FROM stacks WHERE slug = ?":                                             true,
		"SELECT d.* FROM deploys d JOIN stacks s ON s.slug = d.service WHERE d.id = ?":    true,
		"DELETE FROM dns_exposures WHERE service = ?":                                     true,
		"SELECT * FROM stacks WHERE slug = ? AND machine = ?":                             false,
		"SELECT * FROM stacks WHERE id = ?":                                               false,
		"UPDATE stacks SET name = ? WHERE id = ?":                                         false,
		"SELECT s.id FROM stacks s JOIN projects p ON p.id = s.project_id WHERE p.name=?": false,
	} {
		if got := matchesStackNameAlone(sql); got != want {
			t.Errorf("matchesStackNameAlone(%q) = %v, want %v", sql, got, want)
		}
	}
}
