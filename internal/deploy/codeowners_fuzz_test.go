package deploy

import (
	"testing"
)

// FuzzParseCodeOwners: CODEOWNERS is repository text anyone who merges can edit, so any file parses inside its caps
// or is refused, and matching any path against it never panics.
func FuzzParseCodeOwners(f *testing.F) {
	f.Add([]byte("# owners\n* @acme/core\n/docs/ alice@example.com\n**/api/** @alice\nsrc/*.go @bob\n\\#x @c\n[a] @d\n"), "src/api/x.go")
	f.Add([]byte("**/**/**/**/** @a\n/a/**/b/* @b"), "app:///a/x/b/c")
	f.Fuzz(func(t *testing.T, text []byte, path string) {
		co, err := ParseCodeOwners(text)
		if err != nil {
			return
		}
		if len(co.Lines) > maxCodeOwnersLines {
			t.Fatalf("%d lines kept", len(co.Lines))
		}
		for _, l := range co.Lines {
			if len(l.Owners) > maxOwnersPerLine || l.Number < 1 || l.match == nil {
				t.Fatalf("line %+v outside its caps", l)
			}
		}
		if l, ok := owningLine(co, path); ok && l.Number < 1 {
			t.Fatalf("owning line %+v", l)
		}
	})
}
