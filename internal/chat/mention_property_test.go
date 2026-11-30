package chat

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
)

var handleChars = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// FuzzParseMentions_NeedsABoundaryBeforeTheAt holds the rule an email address once broke: an @ glued to a word
// character or a dot starts no mention, and one after a space, line start or punctuation always does.
func FuzzParseMentions_NeedsABoundaryBeforeTheAt(f *testing.F) {
	f.Add("ann", "x")
	f.Add("a.b", "sam")
	f.Add("note", "onik-97")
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
	rng := rand.New(rand.NewPCG(1, 2))
	handles := []string{"alice", "bob", "lena", "sam-2", "carol_x"}
	for range 300 {
		var body strings.Builder
		var want []string
		seen := map[string]bool{}
		for range 1 + rng.IntN(6) {
			h := handles[rng.IntN(len(handles))]
			body.WriteString([]string{"hi ", "\n", "(", "cc: ", "note x@mail.example.com "}[rng.IntN(5)])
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
	}
}
