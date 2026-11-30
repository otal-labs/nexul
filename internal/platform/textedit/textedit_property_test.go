package textedit

import (
	"strings"
	"testing"
)

func countAt(text, find string) int {
	n := 0
	for i := 0; i+len(find) <= len(text); i++ {
		if text[i:i+len(find)] == find {
			n++
		}
	}
	return n
}

// FuzzApply_ReplacesExactlyTheOnePlaceFindOccurs holds Apply to a naive oracle: it edits only when find occurs once
// (overlaps counted) and otherwise returns an error and no text.
func FuzzApply_ReplacesExactlyTheOnePlaceFindOccurs(f *testing.F) {
	f.Add("aaa", "aa", "b", "b", "c")
	f.Add("a b", "a", "b", "b", "c")
	f.Add("one two one two one", "one", "1", "two", "2")
	f.Add("alpha beta", "alpha", "gamma", "gamma beta", "done")
	f.Add("abab", "aba", "", "b", "x")
	f.Add("", "", "x", "", "y")
	f.Fuzz(func(t *testing.T, text, find1, replace1, find2, replace2 string) {
		got, err := Apply(text, []Edit{{find1, replace1}, {find2, replace2}})

		want, wantOK := text, true
		for _, e := range []Edit{{find1, replace1}, {find2, replace2}} {
			if e.Find == "" || countAt(want, e.Find) != 1 {
				wantOK = false
				break
			}
			want = strings.Replace(want, e.Find, e.Replace, 1)
		}
		if wantOK != (err == nil) {
			t.Fatalf("Apply(%q, %q->%q, %q->%q) err = %v, oracle ok = %v", text, find1, replace1, find2, replace2, err, wantOK)
		}
		if err != nil && got != "" {
			t.Fatalf("a failed Apply returned %q, want no text", got)
		}
		if err == nil && got != want {
			t.Fatalf("Apply(%q) = %q, want %q", text, got, want)
		}
	})
}
