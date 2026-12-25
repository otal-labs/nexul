package richtext

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mirrortest"
)

func TestMarkdownToDoc_BasicStructure(t *testing.T) {
	doc, err := MarkdownToDoc("# Hello\n\nThis is **bold** and *italic*.")
	require.NoError(t, err)

	require.Len(t, doc.Content, 2)
	heading := doc.Content[0]
	assert.Equal(t, "heading", heading.Type)
	assert.Equal(t, 1, heading.Attrs["level"])
	assert.Equal(t, "Hello", heading.Content[0].Text)

	para := doc.Content[1]
	assert.Equal(t, "paragraph", para.Type)
	texts := collectText(para.Content)
	require.Len(t, texts, 5)
	assert.Equal(t, "This is ", texts[0].Text)
	assert.Equal(t, "bold", texts[1].Text)
	assert.Equal(t, "bold", texts[1].Marks[0].Type)
	assert.Equal(t, "italic", texts[3].Marks[0].Type)
}

// markdownToJSON is a test-only convenience wrapping MarkdownToDoc and MarshalJSON, because production code has no caller for the combined step.
func markdownToJSON(md string) (string, error) {
	doc, err := MarkdownToDoc(md)
	if err != nil {
		return "", err
	}
	return MarshalJSON(doc)
}

func TestMarkdownToJSON_RoundTrip(t *testing.T) {
	tests := []struct {
		name string
		md   string
	}{
		{"empty", ""},
		{"plain paragraph", "just some text"},
		{"heading + para", "# Title\n\nBody text."},
		{"bold italic strike", "**bold** *italic* ~~strike~~"},
		{"inline code", "use `go build` here"},
		{"fenced code", "```go\npackage main\n```"},
		{"bullet list", "- one\n- two\n- three"},
		{"ordered list", "1. first\n2. second"},
		{"blockquote", "> quoted line"},
		{"hr", "---"},
		{"link", "see [docs](https://example.com) please"},
		{"hard break", "line one  \nline two"},
		{"nested list", "- a\n  - b\n- c"},
		{"autolink", "visit https://example.com now"},
		{"emphasis nesting", "***both*** and **only**"},
		{"inline html", "text <u>underlined</u> more"},
		{"raw html", "<div>raw block</div>"},
		{"image flattened", "![alt](img.png)"},
		{"ordered with start", "3. three\n4. four"},
		{"nested blockquote", "> outer\n>\n> > inner"},
		{"list with code", "- item\n\n  ```go\n  x\n  ```"},
		{"emphasis mixed", "a **b *c* d** e"},
		{"table with marks, pipes, and alignment", "| Step | **Owner** |\n|:--|:-:|\n| `a \\| b` | [runbook](https://example.com) |\n| x \\| y | one<br>two |"},
		{"task and plain items", "- a\n- [ ] b\n- c"},
		{"table between paragraphs", "before\n\n| H |\n|---|\n| v |\n\nafter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jsonStr, err := markdownToJSON(tt.md)
			require.NoError(t, err)
			require.True(t, IsStructured(jsonStr), "output must be structured")

			back, err := JSONToMarkdown(jsonStr)
			require.NoError(t, err)

			// Re-parse the markdown we produced: it must stay stable.
			again, err := markdownToJSON(back)
			require.NoError(t, err)
			assert.Equal(t, jsonStr, again, "markdown round-trip must be idempotent")
		})
	}
}

func TestMarkdownRoundTrip_KeepsSourceText(t *testing.T) {
	tests := []struct {
		name string
		md   string
	}{
		{"code span with underscores", "call `ticket_list` then `memory_get`"},
		{"code span with markdown punctuation", "use `*args`, `[x]`, `#tag`, `a~b` and `C:\\path`"},
		{"prose underscores stay escaped", "plain ticket\\_list and `ticket_list`"},
		{"table", "| Role | Nexul label | Meaning |\n| --- | --- | --- |\n| needs-triage | `needs_triage` | Needs evaluation |"},
		{"code in table cells", "| Code | Meaning |\n| --- | --- |\n| `session_checkpoint/1` | `target_not_met` |"},
		{"task list", "- [ ] a\n- [x] b"},
		{"nested task list", "- [ ] a\n  - [x] nested\n  - plain\n- [ ] c"},
		{"list nested under a numbered item", "1. Move the ticket:\n   - Merged: testing.\n   - Open: review.\n2. Next."},
		{"list nested under a two-digit number", "9. nine\n10. ten\n    - nested\n11. eleven"},
		{"task item with marks", "- [x] a **bold** [l](https://example.com)"},
		{"code span holding a backtick", "run ``a`b_c`` here"},
		{"code span edged by backticks", "quote `` `x_y` `` literally"},
		{"code span edged by spaces", "pad `  a_b  ` kept"},
		{"code inside bold and link", "**`x_y`** and [`a_b`](https://example.com)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			back := tt.md
			for range 10 {
				stored, err := Normalize(back)
				require.NoError(t, err)
				back, err = ToMarkdown(stored)
				require.NoError(t, err)
			}
			assert.Equal(t, tt.md, back)
		})
	}
}

// TestMarkdownRead_KeepsWhatItCannotShow reads what the editor has no block for: an HTML block and an image inside a line
// were dropped, an address became a link to nowhere, and an escape in a label gained a backslash on every save.
func TestMarkdownRead_KeepsWhatItCannotShow(t *testing.T) {
	tests := []struct{ name, md, want string }{
		{"html block", "<details>\n<summary>Log</summary>\n\nline\n\n</details>", "\\<details>  \n\\<summary>Log</summary>\n\nline\n\n\\</details>"},
		{"html comment", "<!-- note -->\n\ntext", "text"},
		{"image under a line", "The error:\n![shot](/api/attachments/a-1)\nand after", "The error:\n\n![shot](/api/attachments/a-1)\n\nand after"},
		{"two images in a line", "![a](/api/attachments/a-1) ![b](/api/attachments/a-2)", "![a](/api/attachments/a-1)\n\n![b](/api/attachments/a-2)"},
		{"image in a heading", "# ![logo](/api/attachments/a-1) Acme", "# Acme\n\n![logo](/api/attachments/a-1)"},
		{"image in a list item", "- step\n  ![a](/api/attachments/a-1)", "- step\n\n  ![a](/api/attachments/a-1)"},
		{"image in a table", "| a |\n| --- |\n| see ![b](/api/attachments/a-1) |", "| a |\n| --- |\n| see<br>![b](/api/attachments/a-1) |"},
		{"badge", "[![build](https://example.com/b.svg)](https://example.com)", "[build](https://example.com)"},
		{"email", "ask alice@example.com", "ask [alice@example.com](mailto:alice@example.com)"},
		{"www", "see www.example.com/x", "see [www.example.com/x](http://www.example.com/x)"},
		{"windows line ends", "```\r\na\r\nb\r\n```\r\n", "```\na\nb\n```"},
		{"mention label", "[Fix my\\_file \\[1\\] **now**](/tickets/t-1)", "[Fix my\\_file \\[1\\] now](/tickets/t-1)"},
		{"image name and title", "![my\\_file \\[1\\]](/api/attachments/a-1 \"say \\\"hi\\\"\")", "![my\\_file \\[1\\]](/api/attachments/a-1 \"say \\\"hi\\\"\")"},
		{"address with spaces and brackets", "[a](<https://example.com/a b>) [c](<https://example.com/(d>)", "[a](<https://example.com/a b>) [c](<https://example.com/(d>)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mustSave(t, tt.md)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.want, mustSave(t, got))
		})
	}
}

func TestIsStructured(t *testing.T) {
	assert.True(t, IsStructured(`{"type":"doc","content":[{"type":"paragraph"}]}`))
	assert.True(t, IsStructured(`[{"type":"paragraph"}]`))
	assert.False(t, IsStructured(""))
	assert.False(t, IsStructured("# markdown heading"))
	assert.False(t, IsStructured("plain text"))
	assert.False(t, IsStructured(`{"type":"not-a-doc"}`))
}

func TestNormalize(t *testing.T) {
	t.Run("structured passes through", func(t *testing.T) {
		body := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`
		got, err := Normalize(body)
		require.NoError(t, err)
		assert.Equal(t, body, got)
	})
	t.Run("markdown converts", func(t *testing.T) {
		got, err := Normalize("# Hi")
		require.NoError(t, err)
		require.True(t, IsStructured(got))
		md, err := JSONToMarkdown(got)
		require.NoError(t, err)
		assert.Equal(t, "# Hi", md)
	})
	t.Run("empty becomes empty doc", func(t *testing.T) {
		got, err := Normalize("")
		require.NoError(t, err)
		require.True(t, IsStructured(got))
	})
}

func TestToMarkdown(t *testing.T) {
	t.Run("legacy markdown passes through", func(t *testing.T) {
		got, err := ToMarkdown("plain markdown body")
		require.NoError(t, err)
		assert.Equal(t, "plain markdown body", got)
	})
	t.Run("structured converts", func(t *testing.T) {
		got, err := ToMarkdown(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`)
		require.NoError(t, err)
		assert.Equal(t, "hi", got)
	})
	t.Run("code over two lines gains nothing", func(t *testing.T) {
		got, err := ToMarkdown(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"bun install\n--frozen-lockfile","marks":[{"type":"code"}]}]}]}`)
		require.NoError(t, err)
		assert.Equal(t, "`bun install --frozen-lockfile`", got)
	})
	t.Run("breaks at a paragraph's end leave no mark", func(t *testing.T) {
		got, err := ToMarkdown(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Best,"},{"type":"hardBreak"},{"type":"hardBreak"}]}]}`)
		require.NoError(t, err)
		assert.Equal(t, "Best,", got)
	})
}

func TestPlainText_JoinsBlocksAndKeepsMentionLabels(t *testing.T) {
	body := `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Plan"}]},{"type":"paragraph","content":[{"type":"text","text":"ask "},{"type":"mention","attrs":{"type":"person","id":"u-1","label":"lena"}},{"type":"text","text":" soon","marks":[{"type":"bold"}]}]},{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"first"}]}]},{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"second"}]}]}]}]}`
	assert.Equal(t, "Plan ask lena soon first second", PlainText(body))
	assert.Equal(t, "# legacy **markdown**", PlainText("# legacy **markdown**"))
}

func TestUnmarshalErrors(t *testing.T) {
	_, err := UnmarshalJSON("")
	require.Error(t, err)
	_, err = UnmarshalJSON("{not json")
	require.Error(t, err)
}

func TestEscapeMarkdownText(t *testing.T) {
	got := escapeMarkdownText(`a * b _ c ` + "`" + ` d [ e ] f # g ~ h \ i`)
	assert.Equal(t, `a \* b \_ c \`+"`"+` d \[ e \] f \# g \~ h \\ i`, got)
}

func TestUnmarshalJSON_ArrayForm(t *testing.T) {
	doc, err := UnmarshalJSON(`[{"type":"paragraph"}]`)
	require.NoError(t, err)
	assert.Equal(t, "doc", doc.Type)
	require.Len(t, doc.Content, 1)
}

func collectText(nodes []Node) []Node {
	var out []Node
	for _, n := range nodes {
		if n.Type == "text" {
			out = append(out, n)
		}
	}
	return out
}

var _ = strings.TrimSpace

func TestMarkdownToJSON_SpecificNodes(t *testing.T) {
	tests := []struct {
		md       string
		wantType string
	}{
		{"3. three\n4. four", "orderedList"},
		{"> quote", "blockquote"},
		{"```go\nx\n```", "codeBlock"},
		{"- item with ![img](x.png)", "bulletList"},
	}
	for _, tt := range tests {
		t.Run(tt.md, func(t *testing.T) {
			doc, err := MarkdownToDoc(tt.md)
			require.NoError(t, err)
			require.NotEmpty(t, doc.Content)
			assert.Equal(t, tt.wantType, doc.Content[0].Type)
		})
	}
}

func TestMarkdownToDoc_TightListItemIsParagraph(t *testing.T) {
	doc, err := MarkdownToDoc("- one\n- two")
	require.NoError(t, err)
	list := doc.Content[0]
	require.Equal(t, "bulletList", list.Type)
	require.Len(t, list.Content, 2)
	item := list.Content[0]
	require.Equal(t, "listItem", item.Type)
	require.Equal(t, "paragraph", item.Content[0].Type)
}

func TestMarkdownToDoc_HardBreakRoundTrip(t *testing.T) {
	doc, err := MarkdownToDoc("line one  \nline two")
	require.NoError(t, err)
	para := doc.Content[0]
	require.Equal(t, "paragraph", para.Type)
	var hasBreak bool
	for _, c := range para.Content {
		if c.Type == "hardBreak" {
			hasBreak = true
		}
	}
	assert.True(t, hasBreak, "hard break node present")

	body, err := MarshalJSON(doc)
	require.NoError(t, err)
	md, err := JSONToMarkdown(body)
	require.NoError(t, err)
	assert.Contains(t, md, "line one")
	assert.Contains(t, md, "line two")
}

func TestJSONToMarkdown_RichDoc(t *testing.T) {
	doc := &Doc{Type: "doc", Content: []Node{
		{Type: "heading", Attrs: map[string]any{"level": 2}, Content: []Node{{Type: "text", Text: "Section"}}},
		{Type: "paragraph", Content: []Node{{Type: "text", Text: "bold", Marks: []Mark{{Type: "bold"}}}}},
		{Type: "codeBlock", Attrs: map[string]any{"language": "go"}, Content: []Node{{Type: "text", Text: "package x"}}},
		{Type: "blockquote", Content: []Node{{Type: "paragraph", Content: []Node{{Type: "text", Text: "quoted"}}}}},
		{Type: "bulletList", Content: []Node{{Type: "listItem", Content: []Node{{Type: "paragraph", Content: []Node{{Type: "text", Text: "a"}}}}}}},
		{Type: "horizontalRule"},
		{Type: "paragraph", Content: []Node{{Type: "text", Text: "link", Marks: []Mark{{Type: "link", Attrs: map[string]any{"href": "https://x.com"}}}}}},
	}}
	body, err := MarshalJSON(doc)
	require.NoError(t, err)
	md, err := JSONToMarkdown(body)
	require.NoError(t, err)
	assert.Contains(t, md, "## Section")
	assert.Contains(t, md, "**bold**")
	assert.Contains(t, md, "```go")
	assert.Contains(t, md, "> quoted")
	assert.Contains(t, md, "- a")
	assert.Contains(t, md, "---")
	assert.Contains(t, md, "[link](https://x.com)")
}

func TestMarkdownToDoc_IndentedCodeBlock(t *testing.T) {
	doc, err := MarkdownToDoc("    indented code")
	require.NoError(t, err)
	require.Equal(t, "codeBlock", doc.Content[0].Type)
}

func TestMarkdownToDoc_AutoLinkInParagraph(t *testing.T) {
	doc, err := MarkdownToDoc("visit https://example.com now")
	require.NoError(t, err)
	para := doc.Content[0]
	var found bool
	for _, c := range para.Content {
		if c.Type == "text" && len(c.Marks) == 1 && c.Marks[0].Type == "link" {
			found = true
		}
	}
	assert.True(t, found, "autolink mark found in paragraph")
}

func TestMarkdownToDoc_StrikethroughInline(t *testing.T) {
	doc, err := MarkdownToDoc("a ~~gone~~ b")
	require.NoError(t, err)
	para := doc.Content[0]
	var found bool
	for _, c := range para.Content {
		if c.Type == "text" && len(c.Marks) == 1 && c.Marks[0].Type == "strike" {
			found = true
		}
	}
	assert.True(t, found, "strike mark found")
}

func TestMarkdownToDoc_ImageInsideEmphasis(t *testing.T) {
	doc, err := MarkdownToDoc("*text with ![alt](img.png) inside*")
	require.NoError(t, err)
	require.NotEmpty(t, doc.Content)
	assert.Equal(t, "paragraph", doc.Content[0].Type)
}

func TestJSONToMarkdown_UnknownNodeFlattens(t *testing.T) {
	doc := &Doc{Type: "doc", Content: []Node{
		{Type: "custom", Content: []Node{{Type: "text", Text: "kept text"}}},
	}}
	body, err := MarshalJSON(doc)
	require.NoError(t, err)
	md, err := JSONToMarkdown(body)
	require.NoError(t, err)
	assert.Equal(t, "kept text", md)
}

func TestMarkdownToDoc_SoleImageParagraphIsImageNode(t *testing.T) {
	doc, err := MarkdownToDoc("before\n\n![A shot](/api/attachments/abc \"Title\")\n\nafter")
	require.NoError(t, err)
	require.Len(t, doc.Content, 3)
	assert.Equal(t, "image", doc.Content[1].Type)
	assert.Equal(t, map[string]any{"src": "/api/attachments/abc", "alt": "A shot", "title": "Title"}, doc.Content[1].Attrs)
}

func TestImageMarkdown_RoundTrip(t *testing.T) {
	md := "![shot](/api/attachments/abc)"
	doc, err := MarkdownToDoc(md)
	require.NoError(t, err)
	body, err := MarshalJSON(doc)
	require.NoError(t, err)
	got, err := JSONToMarkdown(body)
	require.NoError(t, err)
	assert.Equal(t, md, got)

	titled := &Doc{Type: "doc", Content: []Node{{Type: "image", Attrs: map[string]any{"src": "/x.png", "alt": "a*b", "title": "T"}}}}
	body, err = MarshalJSON(titled)
	require.NoError(t, err)
	got, err = JSONToMarkdown(body)
	require.NoError(t, err)
	assert.Equal(t, `![a\*b](/x.png "T")`, got)
}

func TestSnippet(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		limit int
		want  string
	}{
		{"skips empty blocks and headings to the first prose", `{"type":"doc","content":[{"type":"paragraph"},{"type":"heading","content":[{"type":"text","text":"Spec"}]},{"type":"paragraph","content":[{"type":"text","text":"Deploy "},{"type":"text","text":"notes","marks":[{"type":"bold"}]}]}]}`, 100, "Deploy notes"},
		{"a body of headings alone takes the first", `{"type":"doc","content":[{"type":"heading","content":[{"type":"text","text":"Spec"}]}]}`, 100, "Spec"},
		{"legacy markdown takes its first line without the heading marks", "\n## Rollback plan\nsecond line", 100, "Rollback plan"},
		{"cuts to the limit in runes", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"ééééé"}]}]}`, 3, "ééé"},
		{"an empty doc has none", `{"type":"doc","content":[]}`, 100, ""},
		{"a list keeps its items apart", `{"type":"doc","content":[{"type":"orderedList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Roll back."}]}]},{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Post it."}]}]}]}]}`, 100, "Roll back. · Post it."},
		{"a hard break reads as a separator", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Swimlane spec approved"},{"type":"hardBreak"},{"type":"text","text":"Bob owns the export"}]}]}`, 100, "Swimlane spec approved · Bob owns the export"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Snippet(tt.body, tt.limit))
		})
	}
}

// The editor's own JSON for a table carries span and width attrs on every cell; a note's save renders it through here.
func TestJSONToMarkdown_EditorTable_RendersGFMTable(t *testing.T) {
	cell := func(typ, align string, content ...Node) Node {
		attrs := map[string]any{"colspan": 1.0, "rowspan": 1.0, "colwidth": nil, "align": nil}
		if align != "" {
			attrs["align"] = align
		}
		return Node{Type: typ, Attrs: attrs, Content: []Node{{Type: "paragraph", Content: content}}}
	}
	text := func(s string, marks ...string) Node {
		n := Node{Type: "text", Text: s}
		for _, m := range marks {
			n.Marks = append(n.Marks, Mark{Type: m})
		}
		return n
	}
	doc := &Doc{Type: "doc", Content: []Node{{Type: "table", Content: []Node{
		{Type: "tableRow", Content: []Node{cell("tableHeader", "", text("Step")), cell("tableHeader", "right", text("Owner", "bold"))}},
		{Type: "tableRow", Content: []Node{cell("tableCell", "", text("a|b", "code")), cell("tableCell", "", text("x | y"), Node{Type: "hardBreak"}, text("z"))}},
		{Type: "tableRow", Content: []Node{cell("tableCell", ""), cell("tableCell", "", Node{Type: "text", Text: "docs", Marks: []Mark{{Type: "link", Attrs: map[string]any{"href": "https://example.com"}}}})}},
	}}}}
	body, err := MarshalJSON(doc)
	require.NoError(t, err)

	got, err := JSONToMarkdown(body)
	require.NoError(t, err)
	assert.Equal(t, "| Step | **Owner** |\n| --- | ---: |\n| `a\\|b` | x \\| y<br>z |\n|  | [docs](https://example.com) |", got)
}

func TestToMarkdown_ReadsOldChecklistBulletsAsTasks(t *testing.T) {
	item := func(runs ...string) string {
		inline := ""
		for i, r := range runs {
			if i > 0 {
				inline += ","
			}
			inline += `{"type":"text","text":"` + r + `"}`
		}
		return `{"type":"listItem","content":[{"type":"paragraph","content":[` + inline + `]}]}`
	}
	doc := func(blocks ...string) string {
		return `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`
	}
	list := func(items ...string) string {
		return `{"type":"bulletList","content":[` + strings.Join(items, ",") + `]}`
	}
	tests := []struct {
		name string
		body string
		want string
	}{
		{"open and done items", doc(list(item("[ ] one"), item("[x] two"), item("[X] three"))), "- [ ] one\n- [x] two\n- [x] three"},
		{"plain bullets stay beside them", doc(list(item("[ ] one"), item("plain"))), "- [ ] one\n\n- plain"},
		{"the rest of the first line is kept", doc(list(item("[x] ", "tail"))), "- [x] tail"},
		{"a nested list is upgraded too", doc(list(`{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"top"}]},` + list(item("[ ] inner")) + `]}`)), "- top\n  - [ ] inner"},
		{"a bullet that merely mentions a box is untouched", doc(list(item("see [ ] below"))), "- see \\[ \\] below"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToMarkdown(tt.body)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSnippet_SharedCases_MatchTheClientsCopy(t *testing.T) {
	cases := mirrortest.Load(t).Snippets
	require.NotEmpty(t, cases)
	for _, c := range cases {
		require.Equal(t, c.Want, Snippet(c.Body, 1000), c.Name)
	}
}

// A drawing names its scene file in its title, which a copy once left pointing at the original's, so the copy's drawing
// could never be edited.
func TestRewriteAttachmentRefs_PointsADrawingAtItsOwnCopies(t *testing.T) {
	body, err := MarkdownToDoc("![Drawing](/api/attachments/png \"drawing:/api/attachments/scene\")\n\n[log](/api/attachments/log) [other](/api/attachments/elsewhere)")
	require.NoError(t, err)
	stored, err := MarshalJSON(body)
	require.NoError(t, err)

	copied, err := RewriteAttachmentRefs(stored, map[string]string{"png": "png-2", "scene": "scene-2", "log": "log-2"})
	require.NoError(t, err)
	md, err := ToMarkdown(copied)
	require.NoError(t, err)
	assert.Equal(t, "![Drawing](/api/attachments/png-2 \"drawing:/api/attachments/scene-2\")\n\n[log](/api/attachments/log-2) [other](/api/attachments/elsewhere)", md)
}
