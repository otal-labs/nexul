package stacksync

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMatch_NamesBeforeSlugs: a stack belongs to the entry that names it, whatever the order, and only one no entry names
// is found by the slug it kept.
func TestMatch_NamesBeforeSlugs(t *testing.T) {
	s := New(Deps{Slug: strings.ToLower})
	held := []Stack{{ID: "1", Name: "portal", Slug: "shop", Machine: "m1"}, {ID: "2", Name: "Web", Slug: "api", Machine: "m1"}, {ID: "3", Name: "web", Slug: "web", Machine: "m1"}}
	entries := func(names ...string) []fileStack {
		out := make([]fileStack, 0, len(names))
		for i, n := range names {
			out = append(out, fileStack{edit: Edit{Name: n, Machine: "m1"}, line: i + 1})
		}
		return out
	}
	for name, tc := range map[string]struct {
		file []fileStack
		want []int
	}{
		"the old name first":        {entries("shop", "portal"), []int{-1, 0}},
		"the new name first":        {entries("portal", "shop"), []int{0, -1}},
		"only the old name":         {entries("shop"), []int{0}},
		"two names that share case": {entries("web", "Web"), []int{2, 1}},
		"another machine's":         {[]fileStack{{edit: Edit{Name: "web", Machine: "m2"}}}, []int{-1}},
	} {
		got, err := s.match(held, tc.file)
		require.NoError(t, err, name)
		assert.Equal(t, tc.want, got, name)
	}
	for name, file := range map[string][]fileStack{"one name twice": entries("new", "new"), "two new names of one slug": entries("New", "new")} {
		_, err := s.match(held, file)
		require.ErrorContains(t, err, "line 2", name)
	}
}
