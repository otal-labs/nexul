package imports

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/richtext"
)

const inlineLink = "](https://example.com/p)"

func genSpan(t *rapid.T) span {
	s := span{text: rapid.SampledFrom([]string{
		"Note:", "word", " and ", "(see)", "50%", "a b", " x", "y ", "snake_case", "AT&T", "x&lt;y", "1. one", "- dash", "$5", "[1]", "a*b", "~", "!",
	}).Draw(t, "text")}
	if s.code = rapid.IntRange(0, 6).Draw(t, "code") == 0; s.code {
		return s
	}
	for _, mark := range []string{"**", "*", "~~", inlineLink} {
		if rapid.IntRange(0, 3).Draw(t, mark) == 0 {
			s.marks = append(s.marks, mark)
		}
	}
	return s
}

// marked lists each character with its marks; a space's say nothing, as emphasis leaves the ones at its ends out.
func marked(b *strings.Builder, text string, marks []string) {
	slices.Sort(marks)
	for _, r := range text {
		if r == ' ' {
			b.WriteString("␣ ")
			continue
		}
		fmt.Fprintf(b, "%c%s ", r, strings.Join(marks, ""))
	}
}

// TestInlineMarkdown_ReadsBackWithItsMarks: Notion and Jira split a text wherever its marks change, so bold text with a
// link in it came in with its asterisks showing.
func TestInlineMarkdown_ReadsBackWithItsMarks(t *testing.T) {
	names := map[string]string{"bold": "**", "italic": "*", "strike": "~~", "link": inlineLink, "code": "`"}
	rapid.Check(t, func(t *rapid.T) {
		spans := rapid.SliceOfN(rapid.Custom(genSpan), 1, 4).Draw(t, "spans")
		var want, got strings.Builder
		for _, s := range spans {
			marks := slices.Clone(s.marks)
			if s.code {
				marks = append(marks, "`")
			}
			marked(&want, s.text, marks)
		}
		md := inlineMarkdown(slices.Clone(spans))
		for _, n := range richtext.MarkdownToDoc("x " + md + " x").Content[0].Content {
			marks := []string{}
			for _, m := range n.Marks {
				marks = append(marks, names[m.Type])
			}
			marked(&got, n.Text, marks)
		}
		if got.String() != "x ␣ "+want.String()+"␣ x " {
			t.Fatalf("%q\nwant %s\ngot  %s", md, want.String(), got.String())
		}
	})
}
