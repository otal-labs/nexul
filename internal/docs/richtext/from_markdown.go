package richtext

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var brTag = regexp.MustCompile(`(?i)^<br\s*/?>$`)

// MarkdownToDoc parses CommonMark/GFM into a Tiptap document; unmappable content flattens to text, never dropped.
func MarkdownToDoc(md string) (*Doc, error) {
	source := []byte(strings.ReplaceAll(md, "\r\n", "\n"))
	gm := goldmark.New(goldmark.WithExtensions(extension.Linkify, Tables, extension.Strikethrough, extension.TaskList))
	doc := gm.Parser().Parse(text.NewReader(source))

	content, err := blocks(doc, source)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 {
		content = []Node{{Type: "paragraph"}}
	}
	return &Doc{Type: "doc", Content: unnested(nil, content, 0, false)}, nil
}

// blocks converts the block-level children of a node into Tiptap block nodes.
func blocks(parent ast.Node, source []byte) ([]Node, error) {
	var out []Node
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if list, ok := child.(*ast.List); ok {
			lists, err := blockLists(list, source)
			if err != nil {
				return nil, err
			}
			out = append(out, lists...)
			continue
		}
		n, err := block(child, source)
		if err != nil {
			return nil, err
		}
		if n.Type != "" {
			out = append(out, liftImages(n)...)
		}
	}
	return out, nil
}

// liftImages takes the images out of a line of text into blocks of their own, where the editor's are: a paragraph splits
// around each, a heading keeps its text and has them under it. It mirrors web/src/components/doc/blockImages.ts.
func liftImages(n Node) []Node {
	isImage := func(c Node) bool { return c.Type == "image" }
	if n.Type != "paragraph" && n.Type != "heading" || !slices.ContainsFunc(n.Content, isImage) {
		return []Node{n}
	}
	var out, images, run []Node
	flush := func() {
		if run = trimRun(run); len(run) > 0 {
			out = append(out, Node{Type: n.Type, Attrs: n.Attrs, Content: run})
		}
		out, images, run = append(out, images...), nil, nil
	}
	for _, c := range n.Content {
		if !isImage(c) {
			run = append(run, c)
			continue
		}
		images = append(images, c)
		if n.Type == "paragraph" {
			flush()
		}
	}
	flush()
	return out
}

// trimRun drops the spaces and breaks that set text apart from an image beside it.
func trimRun(run []Node) []Node {
	for len(run) > 0 {
		first := &run[0]
		first.Text = strings.TrimLeft(first.Text, " ")
		if first.Type != "hardBreak" && (first.Type != "text" || first.Text != "") {
			break
		}
		run = run[1:]
	}
	for len(run) > 0 {
		last := &run[len(run)-1]
		last.Text = strings.TrimRight(last.Text, " ")
		if last.Type != "hardBreak" && (last.Type != "text" || last.Text != "") {
			break
		}
		run = run[:len(run)-1]
	}
	return run
}

func block(n ast.Node, source []byte) (Node, error) {
	switch v := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return blockParagraph(n, source)
	case *ast.Heading:
		return blockHeading(v, source)
	case *ast.Blockquote:
		return blockBlockquote(v, source)
	case *ast.FencedCodeBlock:
		return blockFencedCode(v, source), nil
	case *ast.CodeBlock:
		return blockCodeBlock(v, source), nil
	case *ast.ThematicBreak:
		return Node{Type: "horizontalRule"}, nil
	case *ast.AutoLink:
		return blockAutoLink(v, source), nil
	case *gast.Table:
		return blockTable(v, source)
	case *ast.HTMLBlock:
		return blockHTML(v, source), nil
	default:
		return blockFallback(n, source), nil
	}
}

func blockParagraph(n ast.Node, source []byte) (Node, error) {
	inline, err := inlines(n, source, nil)
	if err != nil {
		return Node{}, err
	}
	return Node{Type: "paragraph", Content: inline}, nil
}

// blockHTML keeps an HTML block as the text it was written as, a line each, like HTML inside a line; the editor holds
// no HTML of its own. A comment or a lone <br> shows nothing, so it leaves nothing.
func blockHTML(v *ast.HTMLBlock, source []byte) Node {
	raw := string(v.Lines().Value(source))
	if v.HasClosure() {
		raw += string(v.ClosureLine.Value(source))
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || brTag.MatchString(raw) || strings.HasPrefix(raw, "<!--") && strings.Index(raw, "-->") == len(raw)-len("-->") {
		return Node{}
	}
	p := Node{Type: "paragraph"}
	for line := range strings.SplitSeq(raw, "\n") {
		if len(p.Content) > 0 {
			p.Content = append(p.Content, Node{Type: "hardBreak"})
		}
		if line = strings.TrimRight(line, " \t"); line != "" {
			p.Content = append(p.Content, Node{Type: "text", Text: line})
		}
	}
	return p
}

func blockHeading(v *ast.Heading, source []byte) (Node, error) {
	inline, err := inlines(v, source, nil)
	if err != nil {
		return Node{}, err
	}
	return Node{Type: "heading", Attrs: map[string]any{"level": v.Level}, Content: inline}, nil
}

func blockBlockquote(v *ast.Blockquote, source []byte) (Node, error) {
	content, err := blocks(v, source)
	if err != nil {
		return Node{}, err
	}
	if len(content) == 0 {
		content = []Node{{Type: "paragraph"}}
	}
	return Node{Type: "blockquote", Content: content}, nil
}

func blockFencedCode(v *ast.FencedCodeBlock, source []byte) Node {
	var lang string
	if l := v.Language(source); l != nil {
		lang = string(l)
	}
	return Node{Type: "codeBlock", Attrs: map[string]any{"language": lang}, Content: codeText(v.Lines(), source)}
}

func blockCodeBlock(v *ast.CodeBlock, source []byte) Node {
	return Node{Type: "codeBlock", Content: codeText(v.Lines(), source)}
}

// codeText is a code block's text node, none when it is empty: the editor opens a doc holding an empty text node blank.
func codeText(lines *text.Segments, source []byte) []Node {
	code := nodeText(lines, source)
	if code == "" {
		return nil
	}
	return []Node{{Type: "text", Text: code}}
}

// blockLists maps a list to the editor's list nodes. A "- [ ]" item becomes a task item, so a list that mixes
// task and plain items splits into one list per run, the way the editor's own parser reads it.
func blockLists(v *ast.List, source []byte) ([]Node, error) {
	var lists []Node
	var items []Node
	var itemsAreTasks bool
	flush := func() {
		if len(items) == 0 {
			return
		}
		lists = append(lists, listNode(v, items, itemsAreTasks))
		items = nil
	}
	for item := v.FirstChild(); item != nil; item = item.NextSibling() {
		if _, ok := item.(*ast.ListItem); !ok {
			continue
		}
		content, err := blocks(item, source)
		if err != nil {
			return nil, err
		}
		checked, isTask := taskState(item)
		isTask = isTask && !v.IsOrdered()
		if isTask != itemsAreTasks {
			flush()
			itemsAreTasks = isTask
		}
		items = append(items, listItemNode(content, checked, isTask))
	}
	flush()
	return lists, nil
}

// taskState reads the "[ ]" or "[x]" marker goldmark parsed at the start of a list item's first line.
func taskState(item ast.Node) (checked, isTask bool) {
	first := item.FirstChild()
	if first == nil {
		return false, false
	}
	box, ok := first.FirstChild().(*gast.TaskCheckBox)
	if !ok {
		return false, false
	}
	return box.IsChecked, true
}

// listItemNode opens every item with a paragraph: a live editor deletes an item that starts with any other block.
func listItemNode(content []Node, checked, isTask bool) Node {
	if len(content) == 0 || content[0].Type != "paragraph" {
		content = append([]Node{{Type: "paragraph"}}, content...)
	}
	if isTask {
		return Node{Type: "taskItem", Attrs: map[string]any{"checked": checked}, Content: content}
	}
	return Node{Type: "listItem", Content: content}
}

func listNode(v *ast.List, items []Node, isTask bool) Node {
	if isTask {
		return Node{Type: "taskList", Content: items}
	}
	if v.IsOrdered() {
		var attrs map[string]any
		if v.Start != 1 {
			attrs = map[string]any{"start": v.Start}
		}
		return Node{Type: "orderedList", Attrs: attrs, Content: items}
	}
	return Node{Type: "bulletList", Content: items}
}

func blockAutoLink(v *ast.AutoLink, source []byte) Node {
	url := string(v.URL(source))
	return Node{Type: "text", Text: url, Marks: []Mark{{Type: "link", Attrs: map[string]any{"href": url}}}}
}

// blockTable maps a GFM table to the editor's table nodes: one paragraph per cell, the header row as tableHeader cells.
func blockTable(v *gast.Table, source []byte) (Node, error) {
	var rows []Node
	for row := v.FirstChild(); row != nil; row = row.NextSibling() {
		cellType := "tableCell"
		if _, ok := row.(*gast.TableHeader); ok {
			cellType = "tableHeader"
		}
		var cells []Node
		for c := row.FirstChild(); c != nil; c = c.NextSibling() {
			cell, ok := c.(*gast.TableCell)
			if !ok {
				continue
			}
			inline, err := inlines(cell, source, nil)
			if err != nil {
				return Node{}, err
			}
			n := Node{Type: cellType, Content: liftImages(Node{Type: "paragraph", Content: inline})}
			if cell.Alignment != gast.AlignNone {
				n.Attrs = map[string]any{"align": cell.Alignment.String()}
			}
			cells = append(cells, n)
		}
		rows = append(rows, Node{Type: "tableRow", Content: cells})
	}
	return Node{Type: "table", Content: rows}, nil
}

// blockFallback flattens unhandled nodes to their text so content is never silently dropped.
func blockFallback(n ast.Node, source []byte) Node {
	var b bytes.Buffer
	_ = ast.Walk(n, func(node ast.Node, entering bool) (ast.WalkStatus, error) { //nolint:errcheck // the walker never returns an error
		if !entering {
			return ast.WalkContinue, nil
		}
		if t, ok := node.(*ast.Text); ok {
			b.Write(t.Value(source))
		}
		if s, ok := node.(*ast.String); ok {
			b.Write(s.Value)
		}
		return ast.WalkContinue, nil
	})
	text := strings.TrimSpace(b.String())
	if text == "" {
		return Node{}
	}
	return Node{Type: "paragraph", Content: []Node{{Type: "text", Text: text}}}
}

func imageNode(img *ast.Image, source []byte) Node {
	attrs := map[string]any{"src": decodeText(img.Destination), "alt": inlineText(img, source)}
	if len(img.Title) > 0 {
		attrs["title"] = decodeText(img.Title)
	}
	return Node{Type: "image", Attrs: attrs}
}

// inlines converts the inline children of a node into Tiptap text nodes, carrying the active mark stack down the tree.
func inlines(parent ast.Node, source []byte, marks []Mark) ([]Node, error) {
	var out []Node
	outer := marks
	underlined, neverCloses := false, false
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if tag := rawTag(child, source); !underlined && !neverCloses && tag == "<u>" {
			if closesUnderline(child, source) {
				underlined, marks = true, withMark(marks, Mark{Type: "underline"})
				continue
			}
			neverCloses = true
		}
		if underlined && rawTag(child, source) == "</u>" {
			underlined, marks = false, outer
			continue
		}
		nodes, err := inlineNodes(child, source, marks)
		if err != nil {
			return nil, err
		}
		out = append(out, nodes...)
	}
	return mergeAdjacentText(out), nil
}

// rawTag is the tag an inline node is, empty for any other node.
func rawTag(n ast.Node, source []byte) string {
	html, ok := n.(*ast.RawHTML)
	if !ok {
		return ""
	}
	return strings.ToLower(string(html.Segments.Value(source)))
}

func closesUnderline(open ast.Node, source []byte) bool {
	for n := open.NextSibling(); n != nil; n = n.NextSibling() {
		if rawTag(n, source) == "</u>" {
			return true
		}
	}
	return false
}

// inlineNodes converts one inline child into zero or more Tiptap nodes, carrying the active mark stack down
// nested spans (emphasis, strikethrough, links).
func inlineNodes(child ast.Node, source []byte, marks []Mark) ([]Node, error) {
	switch v := child.(type) {
	case *ast.Text:
		return inlineTextNode(v, source, marks), nil
	case *ast.String:
		return inlineStringNode(v, marks), nil
	case *ast.CodeSpan:
		return []Node{inlineCodeSpan(child, source, marks)}, nil
	case *ast.Emphasis:
		return inlineEmphasis(v, child, source, marks)
	case *gast.Strikethrough:
		return inlines(child, source, withMark(marks, Mark{Type: "strike"}))
	case *ast.Link:
		return inlineLink(v, child, source, marks)
	case *ast.AutoLink:
		return []Node{inlineAutoLink(v, source, marks)}, nil
	case *ast.RawHTML:
		return inlineRawHTML(v, source, marks), nil
	case *ast.Image:
		// An image inside a link stays the link, as the editor's image holds none.
		if !slices.ContainsFunc(marks, func(m Mark) bool { return m.Type == "link" }) {
			return []Node{imageNode(v, source)}, nil
		}
		return inlineFallback(child, source, marks), nil
	default:
		return inlineFallback(child, source, marks), nil
	}
}

// decodeText resolves backslash escapes and entity references in one pass, as CommonMark reads text; goldmark leaves
// both in the text for its HTML renderer.
func decodeText(raw []byte) string {
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) && util.IsPunct(raw[i+1]) {
			b.WriteByte(raw[i+1])
			i++
			continue
		}
		ref := []byte(nil)
		if raw[i] == '&' {
			ref = entityRef.Find(raw[i:])
		}
		if ref != nil {
			b.Write(util.ResolveEntityNames(util.ResolveNumericReferences(ref)))
			i += len(ref) - 1
			continue
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

func inlineTextNode(v *ast.Text, source []byte, marks []Mark) []Node {
	text := decodeText(v.Value(source))
	if v.SoftLineBreak() && !v.HardLineBreak() {
		text += " "
	}
	if v.HardLineBreak() {
		var out []Node
		if text != "" {
			out = append(out, Node{Type: "text", Text: text, Marks: cloneMarks(marks)})
		}
		return append(out, Node{Type: "hardBreak"})
	}
	if text == "" {
		return nil
	}
	return []Node{{Type: "text", Text: text, Marks: cloneMarks(marks)}}
}

func inlineStringNode(v *ast.String, marks []Mark) []Node {
	text := string(v.Value)
	if text == "" {
		return nil
	}
	return []Node{{Type: "text", Text: text, Marks: cloneMarks(marks)}}
}

func inlineCodeSpan(child ast.Node, source []byte, marks []Mark) Node {
	var b bytes.Buffer
	for c := child.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			b.Write(t.Value(source))
		}
		if s, ok := c.(*ast.String); ok {
			b.Write(s.Value)
		}
	}
	return Node{Type: "text", Text: b.String(), Marks: append(cloneMarks(marks), Mark{Type: "code"})}
}

func inlineEmphasis(v *ast.Emphasis, child ast.Node, source []byte, marks []Mark) ([]Node, error) {
	mark := "italic"
	if v.Level == 2 {
		mark = "bold"
	}
	return inlines(child, source, withMark(marks, Mark{Type: mark}))
}

func inlineLink(v *ast.Link, child ast.Node, source []byte, marks []Mark) ([]Node, error) {
	href := decodeText(v.Destination)
	if kind, id, ok := ParseMentionHref(href); ok {
		label := mentionNodeLabel(kind, inlineText(child, source))
		return []Node{{Type: "mention", Attrs: map[string]any{"type": kind, "id": id, "label": label}}}, nil
	}
	return inlines(child, source, withMark(marks, Mark{Type: "link", Attrs: map[string]any{"href": href}}))
}

// inlineAutoLink links an address written as plain text, which stays the text it was.
func inlineAutoLink(v *ast.AutoLink, source []byte, marks []Mark) Node {
	href := string(v.URL(source))
	if v.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(href, "mailto:") {
		href = "mailto:" + href
	}
	return Node{Type: "text", Text: string(v.Label(source)), Marks: append(cloneMarks(marks), Mark{Type: "link", Attrs: map[string]any{"href": href}})}
}

// inlineRawHTML matches the Tiptap markdown pipeline, which reads <br> as a hard break and other inline HTML as text.
func inlineRawHTML(v *ast.RawHTML, source []byte, marks []Mark) []Node {
	text := strings.TrimSpace(string(v.Segments.Value(source)))
	if text == "" {
		return nil
	}
	if brTag.MatchString(text) {
		return []Node{{Type: "hardBreak"}}
	}
	return []Node{{Type: "text", Text: text, Marks: cloneMarks(marks)}}
}

// inlineFallback flattens unknown inline nodes to text (an image inside a link).
func inlineFallback(child ast.Node, source []byte, marks []Mark) []Node {
	text := strings.TrimSpace(inlineText(child, source))
	if text == "" {
		return nil
	}
	return []Node{{Type: "text", Text: text, Marks: cloneMarks(marks)}}
}

// mergeAdjacentText keeps the document small and round-trippable.
func mergeAdjacentText(nodes []Node) []Node {
	out := make([]Node, 0, len(nodes))
	for len(nodes) > 0 {
		n, run := nodes[0], 1
		for n.Type == "text" && run < len(nodes) && nodes[run].Type == "text" && marksEqual(n.Marks, nodes[run].Marks) {
			run++
		}
		if run > 1 {
			var b strings.Builder
			for _, part := range nodes[:run] {
				b.WriteString(part.Text)
			}
			n.Text = b.String()
		}
		out, nodes = append(out, n), nodes[run:]
	}
	return out
}

func marksEqual(a, b []Mark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type || fmt.Sprint(a[i].Attrs) != fmt.Sprint(b[i].Attrs) {
			return false
		}
	}
	return true
}

// withMark is marks with m inside them; text the editor holds has a kind of mark once, however often it is nested.
func withMark(marks []Mark, m Mark) []Mark {
	if hasMark(marks, m.Type) {
		return marks
	}
	return append(cloneMarks(marks), m)
}

func cloneMarks(marks []Mark) []Mark {
	if len(marks) == 0 {
		return nil
	}
	out := make([]Mark, len(marks))
	copy(out, marks)
	return out
}

func nodeText(segments *text.Segments, source []byte) string {
	return strings.TrimSuffix(string(segments.Value(source)), "\n")
}

// inlineText is the plain text of an inline node (e.g. a link label), flattening any marks inside.
func inlineText(parent ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(parent, func(node ast.Node, entering bool) (ast.WalkStatus, error) { //nolint:errcheck // the walker never returns an error
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := node.(type) {
		case *ast.Text:
			raw := v.Value(source)
			if _, code := v.Parent().(*ast.CodeSpan); code {
				b.Write(raw)
				return ast.WalkContinue, nil
			}
			b.WriteString(decodeText(raw))
		case *ast.String:
			b.Write(v.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}
