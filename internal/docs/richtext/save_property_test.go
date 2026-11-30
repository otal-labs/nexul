package richtext

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func genInline(rng *rand.Rand) string {
	words := []string{"alpha", "ticket_list", "a_b", "x*y", "plain", "C:\\p", "9.", "#tag"}
	w := words[rng.IntN(len(words))]
	switch rng.IntN(5) {
	case 0:
		return "`" + w + "`"
	case 1:
		return "**" + strings.ReplaceAll(w, "*", "") + "**"
	case 2:
		return "[" + strings.ReplaceAll(w, "*", "") + "](https://example.com)"
	}
	return strings.NewReplacer("_", "\\_", "*", "\\*", "#", "\\#", "\\p", "\\\\p", "9.", "9\\.").Replace(w)
}

func genList(rng *rand.Rand, depth int, indent string) string {
	ordered := rng.IntN(2) == 0
	start := 1 + rng.IntN(12)
	if indent != "" {
		start = 1
	}
	var lines []string
	for i := range 1 + rng.IntN(3) {
		marker := "- "
		if ordered {
			marker = fmt.Sprintf("%d. ", start+i)
		}
		lines = append(lines, indent+marker+genInline(rng)+" "+genInline(rng))
		if depth > 0 && rng.IntN(2) == 0 {
			lines = append(lines, genList(rng, depth-1, indent+strings.Repeat(" ", len(marker))))
		}
	}
	return strings.Join(lines, "\n")
}

// TestMarkdownRoundTrip_NestedListsSettleAfterOneSave builds nested bullet and numbered lists of marked text and holds
// the markdown a save writes to a fixed point, so a list under a numbered item no longer drifts on the second save.
func TestMarkdownRoundTrip_NestedListsSettleAfterOneSave(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	for range 300 {
		md := "intro " + genInline(rng) + "\n\n" + genList(rng, 2, "")
		first := mustSave(t, md)
		second := mustSave(t, first)
		if first != second {
			t.Fatalf("source %q\nfirst save  %q\nsecond save %q", md, first, second)
		}
	}
}

func mustSave(t *testing.T, md string) string {
	t.Helper()
	stored, err := Normalize(md)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ToMarkdown(stored)
	if err != nil {
		t.Fatal(err)
	}
	return back
}

// TestParagraphText_ReadsBackAsItselfWhatItStartsWith saves a one-run paragraph whose text is built from marker
// characters, so a leading ">", "-", "+", "<", number-and-dot, indent or "&" reference is tried at the start of a paragraph, a list item and a quote.
func TestParagraphText_ReadsBackAsItselfWhatItStartsWith(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	alphabet := []string{"a", "b", " ", "\t", "&", "#3", ";", "-", "+", ">", "#", "1", "9", ".", ")", "*", "_", "`", "|", "[", "]", "(", "\\", "~", "=", ":", "!"}
	texts := []string{"    code", "\tx", "  two", "&amp; x", "a &#32; b", "&copy;", "\\&amp;", "9. nine", "- dash", "+ plus", "> quote", "-", ">", "1) one", "<b>", "10. ten"}
	for range 3000 {
		var b strings.Builder
		for range 1 + rng.IntN(6) {
			b.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		texts = append(texts, b.String())
	}
	for _, text := range texts {
		text = strings.TrimRight(text, " \t")
		if strings.TrimSpace(text) == "" {
			continue
		}
		paragraph := Node{Type: "paragraph", Content: []Node{{Type: "text", Text: text}}}
		for name, doc := range map[string]Node{
			"paragraph":   paragraph,
			"list item":   {Type: "bulletList", Content: []Node{{Type: "listItem", Content: []Node{paragraph}}}},
			"quote":       {Type: "blockquote", Content: []Node{paragraph}},
			"numbered":    {Type: "orderedList", Content: []Node{{Type: "listItem", Content: []Node{paragraph}}}},
			"nested item": {Type: "bulletList", Content: []Node{{Type: "listItem", Content: []Node{{Type: "paragraph", Content: []Node{{Type: "text", Text: "outer"}}}, {Type: "bulletList", Content: []Node{{Type: "listItem", Content: []Node{paragraph}}}}}}}},
		} {
			want, _ := MarshalJSON(&Doc{Type: "doc", Content: []Node{doc}})
			md, err := ToMarkdown(want)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Normalize(md)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("%s holding %q wrote %q, which reads back as %s, want %s", name, text, md, got, want)
			}
		}
	}
}

// TestSoftLineBreak_KeepsTheWordsApart reads a paragraph written over two lines as two words, not one run-together word.
func TestSoftLineBreak_KeepsTheWordsApart(t *testing.T) {
	for _, md := range []string{"a\nb", "word\n7. x", "- a\n  b", "alpha **beta**\ngamma", "a\nb\n\nc"} {
		got := mustSave(t, md)
		if strings.Contains(got, "ab") || strings.Contains(got, "word7") || strings.Contains(got, "**gamma") {
			t.Fatalf("%q saved as %q, which joins the lines", md, got)
		}
	}
}
