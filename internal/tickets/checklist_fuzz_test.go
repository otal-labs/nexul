package tickets

import (
	"strings"
	"testing"
)

// FuzzOutsideFences: blanking fenced lines keeps every line in place, blanks only lines, and leaves a line no fence
// ever opened before alone; a second pass changes nothing.
func FuzzOutsideFences(f *testing.F) {
	f.Add("## Definition of done\n- [x] a\n```\n- [ ] planted\n```\n- [ ] b")
	f.Add("~~~\n```\n~~~\nafter\n    ```\nkept")
	f.Add("````md\n```\n````  \ntext")
	f.Fuzz(func(t *testing.T, body string) {
		out := outsideFences(body)
		in, got := strings.Split(body, "\n"), strings.Split(out, "\n")
		if len(in) != len(got) {
			t.Fatalf("%d lines became %d", len(in), len(got))
		}
		for i := range in {
			if got[i] != in[i] && got[i] != "" {
				t.Fatalf("line %d %q became %q", i, in[i], got[i])
			}
			if fenceLine.MatchString(in[i]) {
				break
			}
			if got[i] != in[i] {
				t.Fatalf("line %d %q before any fence was blanked", i, in[i])
			}
		}
		if again := outsideFences(out); again != out {
			t.Fatalf("a second pass blanked more: %q", again)
		}
		if c := checklistOf(body); c != nil && (c.Done > c.Total || c.Total == 0) {
			t.Fatalf("checklist %+v", c)
		}
	})
}
