package runner

import (
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestMaskOf_NoSecretOrLineOfOneSurvivesInAnyOutput builds secrets from a tiny alphabet so they overlap, prefix and
// contain each other, then holds the masked text to never showing a secret or a line of a multi-line one.
func TestMaskOf_NoSecretOrLineOfOneSurvivesInAnyOutput(t *testing.T) {
	word := func(minLen, maxLen int) *rapid.Generator[string] {
		return rapid.Custom(func(t *rapid.T) string {
			return strings.Join(rapid.SliceOfN(rapid.SampledFrom([]string{"a", "b", "c", "ab", "\n", "\r\n"}), minLen, maxLen).Draw(t, "pieces"), "")
		})
	}
	rapid.Check(t, func(t *rapid.T) {
		secrets := rapid.SliceOfN(word(1, 5), 1, 3).Draw(t, "secrets")
		var text strings.Builder
		for range rapid.IntRange(1, 5).Draw(t, "runs") {
			text.WriteString(rapid.SampledFrom(secrets).Draw(t, "secret"))
			text.WriteString(word(0, 2).Draw(t, "gap"))
		}
		if err := maskHidesEverySecret(secrets, text.String()); err != "" {
			t.Fatal(err)
		}
	})
	for _, c := range []struct {
		secrets []string
		text    string
	}{
		{[]string{"abc", "abcdef"}, "saw abcdef and abc\n"},
		{[]string{"-----BEGIN KEY-----\nMIIEvQIBADAN\n-----END KEY-----"}, "key line: MIIEvQIBADAN\n"},
		{[]string{"line one\r\nline two"}, "x line two\r\n"},
	} {
		if err := maskHidesEverySecret(c.secrets, c.text); err != "" {
			t.Error(err)
		}
	}
}

// maskHidesEverySecret returns why the mask of secrets shows a secret, or a line of one, somewhere in text.
func maskHidesEverySecret(secrets []string, text string) string {
	mask := maskOf(secrets)
	if mask == nil {
		return ""
	}
	var hidden []string
	for _, s := range secrets {
		hidden = append(hidden, s)
		for line := range strings.SplitSeq(s, "\n") {
			hidden = append(hidden, strings.TrimSuffix(line, "\r"))
		}
	}
	for line := range strings.SplitSeq(text, "\n") {
		if got, want := mask.Replace(line), leftmostLongest(line, hidden); got != want {
			return fmt.Sprintf("secrets %q: line %q masked to %q, want %q", secrets, line, got, want)
		}
	}
	return ""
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
