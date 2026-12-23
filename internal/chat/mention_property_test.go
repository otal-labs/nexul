package chat

import (
	"regexp"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

var handleChars = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// FuzzParseMentions_NeedsABoundaryBeforeTheAt holds the rule an email address once broke: an @ glued to a word
// character or a dot starts no mention, and one after a space, line start or punctuation always does.
func FuzzParseMentions_NeedsABoundaryBeforeTheAt(f *testing.F) {
	f.Add("ann", "x")
	f.Add("a.b", "sam")
	f.Add("note", "oscar-97")
	f.Add("", "lena")
	f.Fuzz(func(t *testing.T, prefix, handle string) {
		if !handleChars.MatchString(handle) || strings.Contains(prefix, "@") {
			return
		}
		for _, glue := range []string{"x", ".", "_"} {
			if got := ParseMentions(prefix + glue + "@" + handle); len(got) != 0 {
				t.Fatalf("%q glued to @%s mentioned %v", glue, handle, got)
			}
		}
		for _, sep := range []string{" ", "\n", ",", "("} {
			got := ParseMentions(prefix + sep + "@" + handle)
			if len(got) == 0 || !strings.EqualFold(got[len(got)-1].Handle, handle) && got[len(got)-1].Kind != MentionAgent {
				t.Fatalf("%q before @%s found %v", sep, handle, got)
			}
		}
	})
}

func TestParseMentions_EveryHandleIsFoundOnceInOrder(t *testing.T) {
	handle := rapid.SampledFrom([]string{"alice", "bob", "lena", "sam-2", "carol_x"})
	lead := rapid.SampledFrom([]string{"hi ", "\n", "(", "cc: ", "note x@mail.example.com "})
	rapid.Check(t, func(t *rapid.T) {
		var body strings.Builder
		var want []string
		seen := map[string]bool{}
		for _, h := range rapid.SliceOfN(handle, 1, 6).Draw(t, "handles") {
			body.WriteString(lead.Draw(t, "lead"))
			body.WriteString("@" + h + " ")
			if !seen[h] {
				seen[h] = true
				want = append(want, h)
			}
		}
		got := ParseMentions(body.String())
		if len(got) != len(want) {
			t.Fatalf("%q: got %v, want %v", body.String(), got, want)
		}
		for i := range want {
			if got[i].Handle != want[i] {
				t.Fatalf("%q: got %v, want %v", body.String(), got, want)
			}
		}
	})
}
