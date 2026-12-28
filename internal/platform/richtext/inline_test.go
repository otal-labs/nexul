package richtext

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

var markKinds = []Mark{{Type: "bold"}, {Type: "italic"}, {Type: "strike"}, {Type: "link", Attrs: map[string]any{"href": "https://example.com/p"}}}

func genImported(t *rapid.T) Node {
	n := Node{Type: "text", Text: rapid.SampledFrom([]string{
		"Note:", "word", " and ", "(see)", "50%", "a b", " x", "y ", "snake_case", "AT&T", "x&lt;y", "1. one", "- dash", "$5", "[1]", "a*b", "~", "!",
	}).Draw(t, "text")}
	if rapid.IntRange(0, 6).Draw(t, "code") == 0 {
		n.Marks = []Mark{{Type: "code"}}
		return n
	}
	for _, mark := range markKinds {
		if rapid.IntRange(0, 3).Draw(t, mark.Type) == 0 {
			n.Marks = append(n.Marks, mark)
		}
	}
	return n
}

// marked lists each character with its marks; a space's say nothing, as emphasis leaves the ones at its ends out.
func marked(nodes []Node) string {
	var b strings.Builder
	for _, n := range nodes {
		var kinds []string
		for _, m := range n.Marks {
			kinds = append(kinds, fmt.Sprint(m.Type, m.Attrs["href"]))
		}
		slices.Sort(kinds)
		for _, r := range n.Text {
			if r == ' ' {
				b.WriteString("␣ ")
				continue
			}
			fmt.Fprintf(&b, "%c%v ", r, kinds)
		}
	}
	return b.String()
}

// Other tools split a text wherever its marks change, so bold text with a link in it once came in with its asterisks showing.
func TestInlineMarkdown_ReadsBackWithItsMarks(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		nodes := rapid.SliceOfN(rapid.Custom(genImported), 1, 4).Draw(t, "nodes")
		md := InlineMarkdown(slices.Clone(nodes))
		got := MarkdownToDoc("x " + md + " x").Content[0].Content
		around := Node{Type: "text", Text: "x "}
		want := slices.Concat([]Node{around}, nodes, []Node{{Type: "text", Text: " x"}})
		if marked(got) != marked(want) {
			t.Fatalf("%q\nwant %s\ngot  %s", md, marked(want), marked(got))
		}
	})
}
