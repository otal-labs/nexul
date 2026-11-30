package runner

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// TestMaskOf_NoSecretOrLineOfOneSurvivesInAnyOutput builds secrets from a tiny alphabet so they overlap, prefix and
// contain each other, then holds the masked text to never showing a secret or a line of a multi-line one.
func TestMaskOf_NoSecretOrLineOfOneSurvivesInAnyOutput(t *testing.T) {
	fixed := []struct {
		secrets []string
		text    string
	}{
		{[]string{"abc", "abcdef"}, "saw abcdef and abc\n"},
		{[]string{"-----BEGIN KEY-----\nMIIEvQIBADAN\n-----END KEY-----"}, "key line: MIIEvQIBADAN\n"},
		{[]string{"line one\r\nline two"}, "x line two\r\n"},
	}
	cases := make([]struct {
		secrets []string
		text    string
	}, 0, 400)
	cases = append(cases, fixed...)
	rng := rand.New(rand.NewPCG(3, 5))
	alphabet := []string{"a", "b", "c", "ab", "\n", "\r\n"}
	word := func(n int) string {
		var b strings.Builder
		for range n {
			b.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		return b.String()
	}
	for range 400 {
		var secrets []string
		for range 1 + rng.IntN(3) {
			secrets = append(secrets, word(1+rng.IntN(5)))
		}
		var text strings.Builder
		for range 1 + rng.IntN(5) {
			text.WriteString(secrets[rng.IntN(len(secrets))])
			text.WriteString(word(rng.IntN(3)))
		}
		cases = append(cases, struct {
			secrets []string
			text    string
		}{secrets, text.String()})
	}

	for _, c := range cases {
		mask := maskOf(c.secrets)
		if mask == nil {
			continue
		}
		var hidden []string
		for _, s := range c.secrets {
			hidden = append(hidden, s)
			for line := range strings.SplitSeq(s, "\n") {
				hidden = append(hidden, strings.TrimSuffix(line, "\r"))
			}
		}
		for line := range strings.SplitSeq(c.text, "\n") {
			if got, want := mask.Replace(line), leftmostLongest(line, hidden); got != want {
				t.Fatalf("secrets %q: line %q masked to %q, want %q", c.secrets, line, got, want)
			}
		}
	}
}

// leftmostLongest hides, scanning left to right, the longest hidden value starting at each position, so no tail of a
// longer value that another one starts is left showing.
func leftmostLongest(line string, hidden []string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		best := 0
		for _, h := range hidden {
			if h != "" && len(h) > best && strings.HasPrefix(line[i:], h) {
				best = len(h)
			}
		}
		if best == 0 {
			out.WriteByte(line[i])
			i++
			continue
		}
		out.WriteString("***")
		i += best
	}
	return out.String()
}
