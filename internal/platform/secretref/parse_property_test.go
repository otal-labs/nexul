package secretref_test

import (
	"strings"
	"testing"
	"unicode"

	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// FuzzParse_AReferenceIsTheWholeValueAndRebuildsExactly holds Parse to the shape a save relies on: a value off the
// manager's scheme is a literal, one on it is a reference only when it splits into three or four parts that are
// non-empty and not edged by white space, and a reference rebuilds to the value it came from.
func FuzzParse_AReferenceIsTheWholeValueAndRebuildsExactly(f *testing.F) {
	for _, seed := range []string{
		"op://Acme/web/port", "op://Acme/web/section/port", "op://Acme/web", "op://Acme/web/a/b/c", "op://",
		"op://Acme//port", "op:// Acme/web/port", "op://Acme/web/port ", "op://Acme/web/ port", "op://Acme/web/ port",
		"op://Acme/web/\u0085port", "see op://Acme/web/port", "https://example.com/a/b", "OP://Acme/web/port", "",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		kind, ref := secretref.Parse(value)
		rest, onScheme := strings.CutPrefix(value, "op://")
		if !onScheme {
			if kind != secretref.Literal {
				t.Fatalf("%q is off the scheme but parsed as %v", value, kind)
			}
			return
		}
		parts := strings.Split(rest, "/")
		wellFormed := len(parts) >= 3 && len(parts) <= 4
		for _, p := range parts {
			wellFormed = wellFormed && p != "" && !unicode.IsSpace([]rune(p)[0]) && !unicode.IsSpace([]rune(p)[len([]rune(p))-1])
		}
		if wellFormed != (kind == secretref.Reference) {
			t.Fatalf("%q parsed as %v, well-formed = %v", value, kind, wellFormed)
		}
		if kind != secretref.Reference {
			return
		}
		rebuilt := []string{ref.Vault, ref.Item, ref.Field}
		if ref.Section != "" {
			rebuilt = []string{ref.Vault, ref.Item, ref.Section, ref.Field}
		}
		if got := "op://" + strings.Join(rebuilt, "/"); got != value {
			t.Fatalf("%q rebuilt as %q", value, got)
		}
	})
}
