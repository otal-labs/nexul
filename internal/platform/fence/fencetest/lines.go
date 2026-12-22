package fencetest

import (
	"strings"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence"
)

// odd is what a name from outside may hold that a reader does not see as written.
var odd = []string{
	"\u202e", "\u200b", "\u2066", "\U000e0041", "\x00", "\x1b[31m", "\u0085", "\xff", "\n", "\r", "\r\n", "\u2028", "\u2029", "\t", " \u200b ", " \x00 ",
}

// Line draws a title or a name as someone outside sends it: ordinary words, most of the time with one odd piece among
// them, since a reader that refuses some odd pieces is only tested by the ones it lets through.
func Line(t *rapid.T, label string) string {
	some := rapid.StringMatching(`[A-Za-z]{1,8}( [A-Za-z]{1,8})?`)
	words := rapid.OneOf(some, some, rapid.Just(""))
	piece := rapid.SampledFrom(append([]string{" ", ""}, odd...))
	return words.Draw(t, label) + piece.Draw(t, label+" has") + words.Draw(t, label+" goes on")
}

// OneLine fails unless shown is one plain line, and what clean gives for it is the same again.
func OneLine(t require.TestingT, shown string, clean func(string) string) {
	require.True(t, utf8.ValidString(shown), "%q is not valid text", shown)
	require.False(t, strings.ContainsFunc(shown, fence.Hidden), "%q holds a character no reader sees", shown)
	require.False(t, strings.ContainsAny(shown, "\n\u2028\u2029"), "%q is more than one line", shown)
	require.Equal(t, shown, clean(shown), "cleaned once more it reads differently")
}
