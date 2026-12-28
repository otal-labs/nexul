package richtext

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func genInline(t *rapid.T) string {
	w := rapid.SampledFrom([]string{"alpha", "ticket_list", "a_b", "x*y", "plain", "C:\\p", "9.", "#tag"}).Draw(t, "word")
	switch rapid.IntRange(0, 4).Draw(t, "mark") {
	case 0:
		return "`" + w + "`"
	case 1:
		return "**" + strings.ReplaceAll(w, "*", "") + "**"
	case 2:
		return "[" + strings.ReplaceAll(w, "*", "") + "](https://example.com)"
	}
	return strings.NewReplacer("_", "\\_", "*", "\\*", "#", "\\#", "\\p", "\\\\p", "9.", "9\\.").Replace(w)
}

func genList(t *rapid.T, depth int, indent string) string {
	ordered := rapid.Bool().Draw(t, "ordered")
	start := 1
	if indent == "" {
		start = rapid.IntRange(1, 12).Draw(t, "start")
	}
	var lines []string
	for i := range rapid.IntRange(1, 3).Draw(t, "items") {
		marker := "- "
		if ordered {
			marker = fmt.Sprintf("%d. ", start+i)
		}
		lines = append(lines, indent+marker+genInline(t)+" "+genInline(t))
		if depth > 0 && rapid.Bool().Draw(t, "nested") {
			lines = append(lines, genList(t, depth-1, indent+strings.Repeat(" ", len(marker))))
		}
	}
	return strings.Join(lines, "\n")
}

// TestMarkdownRoundTrip_NestedListsSettleAfterOneSave builds nested bullet and numbered lists of marked text and holds
// the markdown a save writes to a fixed point, so a list under a numbered item no longer drifts on the second save.
func TestMarkdownRoundTrip_NestedListsSettleAfterOneSave(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		md := "intro " + genInline(rt) + "\n\n" + genList(rt, 2, "")
		first := mustSave(rt, md)
		second := mustSave(rt, first)
		if first != second {
			rt.Fatalf("source %q\nfirst save  %q\nsecond save %q", md, first, second)
		}
	})
}

func mustSave(t rapid.TB, md string) string {
	t.Helper()
	stored := Normalize(md)
	back := ToMarkdown(stored)
	return back
}

// TestParagraphText_ReadsBackAsItselfWhatItStartsWith saves a one-run paragraph whose text is built from marker
// characters, so a leading ">", "-", "+", "<", number-and-dot, indent or "&" reference is tried at the start of a paragraph, a list item and a quote.
func TestParagraphText_ReadsBackAsItselfWhatItStartsWith(t *testing.T) {
	piece := rapid.SampledFrom([]string{"a", "b", " ", "\t", "&", "#3", ";", "-", "+", ">", "#", "1", "9", ".", ")", "*", "_", "`", "|", "[", "]", "(", "\\", "~", "=", ":", "!"})
	rapid.Check(t, func(t *rapid.T) {
		if err := paragraphReadsBack(strings.Join(rapid.SliceOfN(piece, 1, 6).Draw(t, "pieces"), "")); err != "" {
			t.Fatal(err)
		}
	})
	for _, text := range []string{"    code", "\tx", "  two", "&amp; x", "a &#32; b", "&copy;", "\\&amp;", "9. nine", "- dash", "+ plus", "> quote", "-", ">", "1) one", "<b>", "10. ten"} {
		if err := paragraphReadsBack(text); err != "" {
			t.Error(err)
		}
	}
}

// paragraphReadsBack returns how a one-run paragraph holding text, alone or at the start of a list item or a quote,
// fails to read back as itself after a save.
func paragraphReadsBack(text string) string {
	text = strings.TrimRight(text, " \t")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	paragraph := Node{Type: "paragraph", Content: []Node{{Type: "text", Text: text}}}
	if legacyTaskMarker.MatchString(text) {
		return "" // in a list it is a box from before there were task items, and becomes one
	}
	for name, doc := range map[string]Node{
		"paragraph":   paragraph,
		"list item":   {Type: "bulletList", Content: []Node{{Type: "listItem", Content: []Node{paragraph}}}},
		"quote":       {Type: "blockquote", Content: []Node{paragraph}},
		"numbered":    {Type: "orderedList", Content: []Node{{Type: "listItem", Content: []Node{paragraph}}}},
		"nested item": {Type: "bulletList", Content: []Node{{Type: "listItem", Content: []Node{{Type: "paragraph", Content: []Node{{Type: "text", Text: "outer"}}}, {Type: "bulletList", Content: []Node{{Type: "listItem", Content: []Node{paragraph}}}}}}}},
	} {
		want := MarshalJSON(&Doc{Type: "doc", Content: []Node{doc}})
		md := ToMarkdown(want)
		got := Normalize(md)
		if got != want {
			return fmt.Sprintf("%s holding %q wrote %q, which reads back as %s, want %s", name, text, md, got, want)
		}
	}
	return ""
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

// TestMarkdownToDoc_WritesOnlyWhatTheEditorOpens reads random block markdown and holds the result to the editor's schema:
// an empty text node opened the whole doc blank, and a live room deleted a list item that began with code or a heading.
func TestMarkdownToDoc_WritesOnlyWhatTheEditorOpens(t *testing.T) {
	line := rapid.SampledFrom([]string{"", "text", "```", "```go", "~~~", "    code", "# h", "#", "> q", ">", "- a", "-", "- ```", "- # h", "- > q", "- - a", "- ---", "1. a", "1. ```", "- [ ] a", "- [ ]", "- ![x](/y)", "![x](/y)", "  more", "  ```", "|a|b|", "|-|-|", "||", "---", "``", "[](/z)", "**"})
	rapid.Check(t, func(t *rapid.T) {
		md := strings.Join(rapid.SliceOfN(line, 1, 8).Draw(t, "lines"), "\n")
		doc := MarkdownToDoc(md)
		if refused := editorRefuses(Node{Type: "doc", Content: doc.Content}); refused != "" {
			t.Fatalf("%q reads as %s", md, refused)
		}
	})
	for _, md := range []string{"before\n\n```\n```\n\nafter", "- ```\n  make\n  ```", "1. # h", "- ![x](/y)", ">"} {
		doc := MarkdownToDoc(md)
		if refused := editorRefuses(Node{Type: "doc", Content: doc.Content}); refused != "" {
			t.Errorf("%q reads as %s", md, refused)
		}
	}
}

// openers are the containers the web editor's schema gives a first child, and which one it must be when it is held to one.
var openers = map[string]string{"listItem": "paragraph", "taskItem": "paragraph", "blockquote": "", "table": "", "tableCell": "", "tableHeader": ""}

// editorRefuses names the first node the web editor's schema has no place for.
func editorRefuses(n Node) string {
	if n.Type == "text" && n.Text == "" {
		return "an empty text node"
	}
	if first, needs := openers[n.Type]; needs && (len(n.Content) == 0 || first != "" && n.Content[0].Type != first) {
		return "a " + n.Type + " that does not open with a " + first
	}
	holdsInline := slices.Contains([]string{"paragraph", "heading", "codeBlock"}, n.Type)
	for _, c := range n.Content {
		if slices.Contains([]string{"text", "hardBreak", "mention"}, c.Type) != holdsInline {
			return "a " + c.Type + " inside a " + n.Type
		}
		if refused := editorRefuses(c); refused != "" {
			return refused
		}
	}
	return ""
}

// genParagraph is one to three lines of text built from what opens a block at the start of a line.
func genParagraph(t *rapid.T) Node {
	piece := rapid.SampledFrom([]string{"a", "b", " ", "- ", "-", "---", "=", "+ ", "> ", "# ", "1. ", "7) ", "|", ":-", "```", "~~~", "    ", "<b>", "é", "「"})
	var content []Node
	for i := range rapid.IntRange(1, 3).Draw(t, "lines") {
		if i > 0 {
			content = append(content, Node{Type: "hardBreak"})
		}
		if text := strings.TrimRight(strings.Join(rapid.SliceOfN(piece, 1, 4).Draw(t, "pieces"), ""), " "); text != "" {
			content = append(content, Node{Type: "text", Text: text})
		}
	}
	if len(content) == 0 || content[len(content)-1].Type != "text" {
		content = append(content, Node{Type: "text", Text: "end"})
	}
	return Node{Type: "paragraph", Content: content}
}

func genBlocks(t *rapid.T, depth, atLeast int) []Node {
	kinds := []string{"paragraph", "codeBlock", "heading", "image", "horizontalRule"}
	if depth > 0 {
		kinds = append(kinds, "blockquote", "bulletList", "orderedList", "taskList")
	}
	var out []Node
	for range rapid.IntRange(atLeast, 3).Draw(t, "blocks") {
		n := Node{Type: rapid.SampledFrom(kinds).Draw(t, "kind")}
		switch n.Type {
		case "paragraph":
			n = genParagraph(t)
		case "heading":
			n.Attrs, n.Content = map[string]any{"level": 2}, genParagraph(t).Content
			n.Content[0].Text = strings.TrimLeft(n.Content[0].Text, " ")
			if n.Content[0].Text == "" {
				n.Content = []Node{{Type: "text", Text: "h"}}
			}
		case "codeBlock":
			n.Attrs = map[string]any{"language": "go"}
			line := rapid.SampledFrom([]string{"", "x", "    x", "```", "````", "- a", "\t}"})
			if code := strings.Join(rapid.SliceOfN(line, 1, 4).Draw(t, "code"), "\n"); code != "" {
				n.Content = []Node{{Type: "text", Text: code}}
			}
		case "image":
			n.Attrs = map[string]any{"src": "/api/attachments/a-1", "alt": "shot"}
		case "blockquote":
			n.Content = genBlocks(t, depth-1, 1)
		case "bulletList", "orderedList", "taskList":
			// Markdown reads two lists in a row as one.
			if len(out) > 0 && strings.HasSuffix(out[len(out)-1].Type, "List") {
				out = append(out, genParagraph(t))
			}
			n = genListOf(t, n, depth)
		}
		out = append(out, n)
	}
	return out
}

func genListOf(t *rapid.T, n Node, depth int) Node {
	if start := rapid.SampledFrom([]int{1, 3, 9}).Draw(t, "start"); n.Type == "orderedList" && start != 1 {
		n.Attrs = map[string]any{"start": start}
	}
	for range rapid.IntRange(1, 2).Draw(t, "items") {
		item := Node{Type: "listItem", Content: append([]Node{genParagraph(t)}, genBlocks(t, depth-1, 0)...)}
		if n.Type == "taskList" {
			item.Type, item.Attrs = "taskItem", map[string]any{"checked": rapid.Bool().Draw(t, "checked")}
			item.Content[0].Content = append([]Node{{Type: "text", Text: "do"}, {Type: "hardBreak"}}, item.Content[0].Content...)
		}
		n.Content = append(n.Content, item)
	}
	return n
}

// TestBlocks_ReadBackAsWritten saves random nested blocks as markdown, as every find and replace edit saves a whole doc,
// and holds what reads back to the same blocks: two paragraphs in a quote once became one, code lost its indent, a fence
// inside a code block ended it, and a line after a break turned into a list or made the line above it a heading.
func TestBlocks_ReadBackAsWritten(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		want := MarshalJSON(&Doc{Type: "doc", Content: genBlocks(t, 2, 1)})
		md := ToMarkdown(want)
		got := Normalize(md)
		if got != want {
			t.Fatalf("%s\nwrote %q\nread  %s", want, md, got)
		}
	})
}

// markedText is a paragraph's characters with the marks on each, leaving out marks on spaces, which show nothing.
func markedText(nodes []Node) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Type == "hardBreak" {
			text := strings.TrimRight(b.String(), " ")
			b.Reset()
			b.WriteString(text + "<break>")
			continue
		}
		if n.Type != "text" {
			fmt.Fprintf(&b, "<%s %v>", n.Type, n.Attrs["label"])
			continue
		}
		var marks []string
		for _, m := range n.Marks {
			// An address typed as text gains its link.
			if href, _ := m.Attrs["href"].(string); !strings.HasPrefix(href, "https://example.com/a_b") {
				marks = append(marks, m.Type+href)
			}
		}
		slices.Sort(marks)
		for _, r := range n.Text {
			if r == ' ' && !slices.Contains(marks, "code") {
				b.WriteRune(r)
				continue
			}
			fmt.Fprintf(&b, "%c%v", r, marks)
		}
	}
	return strings.TrimSpace(b.String())
}

// TestMarks_ReadBackOnTheSameCharacters saves random runs of bold, italic, struck, underlined, code and linked text side
// by side. A bold run ending in a space or a bracket, or touching a letter or another mark, once read back as asterisks.
func TestMarks_ReadBackOnTheSameCharacters(t *testing.T) {
	piece := rapid.SampledFrom([]string{"ab", "word", " ", ".", ":", "(", ")", "「", "日本", "né", "_", "*", "~", "`", "<", ">", "<u>", "</u>", "<b c=\"_\">", "\\", "&", "&amp;", "12", "[", "]", "!", "|", "https://example.com/a_b#c", "/x_y"})
	rapid.Check(t, func(t *rapid.T) {
		var content []Node
		for range rapid.IntRange(1, 3).Draw(t, "runs") {
			n := Node{Type: "text", Text: strings.Join(rapid.SliceOfN(piece, 1, 3).Draw(t, "pieces"), "")}
			for _, kind := range []string{"link", "bold", "italic", "strike", "underline"} {
				if rapid.IntRange(0, 2).Draw(t, kind) > 0 {
					continue
				}
				m := Mark{Type: kind}
				if kind == "link" {
					m.Attrs = map[string]any{"href": "https://example.com/(x y"}
				}
				n.Marks = append(n.Marks, m)
			}
			switch rapid.IntRange(0, 7).Draw(t, "node") {
			case 0:
				n = Node{Type: "hardBreak"}
			case 1:
				n = Node{Type: "mention", Attrs: map[string]any{"type": "doc", "id": "d-1", "label": "Plan_[1]"}}
			case 2:
				n.Marks = []Mark{{Type: "code"}}
			}
			content = append(content, n)
		}
		content = mergeAdjacentText(append(content, Node{Type: "text", Text: "end"}))
		body := MarshalJSON(&Doc{Type: "doc", Content: []Node{{Type: "paragraph", Content: content}}})
		md := ToMarkdown(body)
		doc := MarkdownToDoc(md)
		if got, want := markedText(doc.Content[0].Content), markedText(content); got != want || len(doc.Content) != 1 {
			t.Fatalf("wrote %q\nread %s\nwant %s", md, got, want)
		}
	})
}

// TestMarks_EveryCombinationInOneWordReadsBack: random runs hardly ever draw the three or four in a row that share marks. In
// "***ab*cd*ef***" the asterisk before "ef" closed the bold, so an edit elsewhere in the doc left the word with two in its text.
func TestMarks_EveryCombinationInOneWordReadsBack(t *testing.T) {
	reads := func(words []string, marks [][]string) {
		var content []Node
		for i, word := range words {
			n := Node{Type: "text", Text: word}
			for _, kind := range marks[i] {
				n.Marks = append(n.Marks, Mark{Type: kind})
			}
			content = append(content, n)
		}
		content = mergeAdjacentText(content)
		md := ToMarkdown(MarshalJSON(&Doc{Type: "doc", Content: []Node{{Type: "paragraph", Content: content}}}))
		doc := MarkdownToDoc(md)
		if got, want := markedText(doc.Content[0].Content), markedText(content); got != want {
			t.Errorf("wrote %q\nread %s\nwant %s", md, got, want)
		}
	}
	var sets [][]string
	for of := range 8 {
		var set []string
		for i, kind := range []string{"bold", "italic", "strike"} {
			if of>>i&1 == 1 {
				set = append(set, kind)
			}
		}
		sets = append(sets, set)
	}
	for _, words := range [][]string{{"ab", "cd", "ef", "gh"}, {"a.", "cd", ".e", "gh"}} {
		for c := range 1 << 12 {
			reads(words, [][]string{sets[c&7], sets[c>>3&7], sets[c>>6&7], sets[c>>9]})
		}
	}
	// A tag between the letter and the asterisks, in an order of marks the web editor doesn't write.
	reads([]string{"a.", "cd", ".e"}, [][]string{{"italic", "bold"}, {"italic"}, {"italic", "underline", "bold"}})
	reads([]string{"ab", ".", "ef", "(g"}, [][]string{{"italic", "bold"}, {"italic"}, {"italic", "bold"}, {"italic", "underline", "bold"}})
}

func written(s string, marks ...Mark) Node { return Node{Type: "text", Text: s, Marks: marks} }

func genRun(t *rapid.T) Node {
	return rapid.SampledFrom([]Node{
		written("plain words"), written("[see] this"), written("1. not a list"), written("a_b *c* `d` | e"),
		written("bold!", Mark{Type: "bold"}), written("two  spaces", Mark{Type: "code"}), written("a | b", Mark{Type: "code"}),
		written("X", Mark{Type: "link", Attrs: map[string]any{"href": "https://x.com/acme"}}),
	}).Draw(t, "run")
}

func genWritten(t *rapid.T) Node {
	return Node{Type: "paragraph", Content: mergeAdjacentText(rapid.SliceOfN(rapid.Custom(genRun), 1, 3).Draw(t, "runs"))}
}

func genBlock(t *rapid.T, depth int) Node {
	kinds := []string{"paragraph", "heading", "codeBlock", "table", "bulletList", "orderedList", "taskList", "blockquote"}
	if depth == 0 {
		kinds = kinds[:1]
	}
	n := Node{Type: rapid.SampledFrom(kinds).Draw(t, "kind")}
	switch n.Type {
	case "paragraph":
		return genWritten(t)
	case "heading":
		n.Attrs, n.Content = map[string]any{"level": float64(2)}, genWritten(t).Content
	case "codeBlock":
		n.Attrs = map[string]any{"language": "go"}
		n.Content = []Node{written(rapid.SampledFrom([]string{"a\n\n  b", "```\nc", "- [x](y)"}).Draw(t, "code"))}
	case "table":
		n.Content = []Node{
			{Type: "tableRow", Content: []Node{{Type: "tableHeader", Content: []Node{genWritten(t)}}, {Type: "tableHeader", Content: []Node{genWritten(t)}}}},
			{Type: "tableRow", Content: []Node{{Type: "tableCell", Content: []Node{genWritten(t)}}, {Type: "tableCell", Content: []Node{genWritten(t)}}}},
		}
	case "blockquote":
		n.Content = []Node{genWritten(t), genBlock(t, depth-1)}
	default:
		for range rapid.IntRange(1, 2).Draw(t, "items") {
			item := Node{Type: "listItem", Content: []Node{genWritten(t)}}
			if n.Type == "taskList" {
				item.Type, item.Attrs = "taskItem", map[string]any{"checked": rapid.Bool().Draw(t, "checked")}
			}
			if rapid.Bool().Draw(t, "more") {
				item.Content = append(item.Content, genBlock(t, depth-1), genBlock(t, depth-1))
			}
			n.Content = append(n.Content, item)
		}
	}
	return n
}

// TestAnyDoc_ReadsBackAsItself: an agent's edit writes the whole doc as markdown and reads it back, so whatever the trip
// changes is changed in the parts the agent never touched.
func TestAnyDoc_ReadsBackAsItself(t *testing.T) {
	block := rapid.Custom(func(t *rapid.T) Node { return genBlock(t, 2) })
	rapid.Check(t, func(t *rapid.T) {
		want := MarshalJSON(&Doc{Type: "doc", Content: rapid.SliceOfN(block, 1, 4).Draw(t, "blocks")})
		md := ToMarkdown(want)
		if got := Normalize(md); got != want {
			t.Fatalf("wrote %q\nwant %s\ngot  %s", md, want, got)
		}
	})
}

// TestMarkdownToDoc_ALinkInBracketsIsNoCheckbox: "- [X](https://x.com/acme)" became a ticked task with the address as its text.
func TestMarkdownToDoc_ALinkInBracketsIsNoCheckbox(t *testing.T) {
	for md, want := range map[string]string{
		"- [X](https://x.com/acme)": "bulletList", "1. [x](https://x.com/acme)": "orderedList", "- [x]y": "bulletList",
		"- [x] done": "taskList", "- [ ]": "taskList", "- [X]": "taskList", "- [ ]\n  - under it": "taskList",
	} {
		doc := MarkdownToDoc(md)
		if doc.Content[0].Type != want {
			t.Errorf("%q reads as a %s, want a %s", md, doc.Content[0].Type, want)
		}
		if strings.Contains(MarshalJSON(doc), `"("`) {
			t.Errorf("%q lost its link", md)
		}
	}
}

// What a page written elsewhere holds as HTML, or beside a comment, is somebody's words too.
func TestMarkdownToDoc_KeepsTheWordsAroundHTML(t *testing.T) {
	for md, want := range map[string]string{
		"<pre>\nkeep\n</pre> and this": "and this",
		"<!-- a note --> and this":     "and this",
		"<!-- a -->\n<!-- b --> this":  "this",
	} {
		if got := PlainText(Normalize(md)); !strings.Contains(got, want) {
			t.Errorf("%q reads as %q, without %q", md, got, want)
		}
	}
}

func TestToMarkdown_TwoLinksSideBySideStayTwo(t *testing.T) {
	link := func(text, href string) Node {
		return written(text, Mark{Type: "link", Attrs: map[string]any{"href": href}})
	}
	want := MarshalJSON(&Doc{Type: "doc", Content: []Node{{Type: "paragraph", Content: []Node{link("one", "https://example.com/1"), link("two", "https://example.com/2")}}}})
	md := ToMarkdown(want)
	if got := Normalize(md); got != want {
		t.Fatalf("wrote %q\nwant %s\ngot  %s", md, want, got)
	}
}

func TestToMarkdown_AnAddressReadsBackAsItIs(t *testing.T) {
	for _, href := range []string{"https://example.com/?a=1&copy;=2", `https://example.com/?q="a"`, `https://example.com/a\_b`, "https://example.com/a b(c", "https://example.com/?a=1&b=2"} {
		want := MarshalJSON(&Doc{Type: "doc", Content: []Node{
			{Type: "paragraph", Content: []Node{written("here", Mark{Type: "link", Attrs: map[string]any{"href": href}})}},
			{Type: "image", Attrs: map[string]any{"src": href, "alt": "shot", "title": `say "hi" &amp; \_go`}},
		}})
		md := ToMarkdown(want)
		if got := Normalize(md); got != want {
			t.Errorf("wrote %q\nwant %s\ngot  %s", md, want, got)
		}
	}
}

// A live room takes a blank body for one with nothing to lose.
func TestBlank_IsOnlyABodyWithNothingInIt(t *testing.T) {
	for body, want := range map[string]bool{
		"": true, "\n": true, MarshalJSON(&Doc{Type: "doc", Content: []Node{{Type: "paragraph"}}}): true,
		"word": false, "---": false, "![x](/y)": false, "# h": false, "\n\nword\n\nword": false,
	} {
		if got := Blank(body); got != want {
			t.Errorf("Blank(%q) = %v", body, got)
		}
	}
}
