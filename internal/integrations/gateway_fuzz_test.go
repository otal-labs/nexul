package integrations

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// FuzzScopeAllows: a token's request names any method and path, so a route is allowed by exactly one scope, the one it
// requires, never by a token missing it, and the denied routes and paths that leave /api never by any token.
func FuzzScopeAllows(f *testing.F) {
	f.Add("POST", "/api/runners/r1/commands")
	f.Add("POST", "/api/runners/enrollments/")
	f.Add("GET", "/api/tickets/../runners")
	f.Add("HEAD", "/api//docs/x")
	f.Add("DELETE", "/api/docs/folders/f1/publication")
	every := slices.Collect(maps.Keys(allScopes))
	f.Fuzz(func(t *testing.T, method, path string) {
		if !scopeAllows(method, path, every) {
			return
		}
		trimmed := strings.TrimSuffix(path, "/")
		if exactDenylist[method+" "+trimmed] || !strings.HasPrefix(trimmed, "/api/") || strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") {
			t.Fatalf("%s %s is allowed", method, path)
		}
		required := requiredScope(method, trimmed, gatewayPrefix(trimmed))
		if !scopeAllows(method, path, []Scope{required}) {
			t.Fatalf("%s %s needs %s but that scope alone is denied", method, path, required)
		}
		if scopeAllows(method, path, slices.DeleteFunc(slices.Clone(every), func(s Scope) bool { return s == required })) {
			t.Fatalf("%s %s is allowed without %s", method, path, required)
		}
	})
}
