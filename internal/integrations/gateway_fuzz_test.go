package integrations

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// FuzzRequireScope: a token's request names any method and path, so a route is allowed by each of the scopes that open it
// alone, never by a token missing them all, and the denied routes and paths that leave /api never by any token.
func FuzzRequireScope(f *testing.F) {
	f.Add("POST", "/api/runners/r1/commands")
	f.Add("POST", "/api/runners/enrollments/")
	f.Add("GET", "/api/tickets/../runners")
	f.Add("HEAD", "/api//docs/x")
	f.Add("DELETE", "/api/docs/folders/f1/publication")
	every := slices.Collect(maps.Keys(allScopes))
	f.Fuzz(func(t *testing.T, method, path string) {
		if requireScope(method, path, every) != nil {
			return
		}
		trimmed := strings.TrimSuffix(path, "/")
		if exactDenylist[method+" "+trimmed] || !strings.HasPrefix(trimmed, "/api/") || strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") {
			t.Fatalf("%s %s is allowed", method, path)
		}
		opening := openedBy(method, path)
		for _, scope := range opening {
			if requireScope(method, path, []Scope{scope}) != nil {
				t.Fatalf("%s %s is opened by %s but that scope alone is denied", method, path, scope)
			}
		}
		if requireScope(method, path, slices.DeleteFunc(slices.Clone(every), func(s Scope) bool { return slices.Contains(opening, s) })) == nil {
			t.Fatalf("%s %s is allowed without any of %v", method, path, opening)
		}
	})
}
