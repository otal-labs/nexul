package richtext

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// JSONToMarkdown renders a canonical Tiptap document as markdown.
func JSONToMarkdown(body string) (string, error) {
	doc, err := UnmarshalJSON(body)
	if err != nil {
		return "", err
	}
	return docToMarkdown(doc)
}

func docToMarkdown(doc *Doc) (string, error) {
	var blocks []string
	for _, n := range upgradeChecklists(doc.Content) {
		rendered, err := renderBlock(n)
		if err != nil {
			return "", err
		}
		blocks = append(blocks, rendered)
	}
	return strings.Join(blocks, "\n\n"), nil
}

func renderBlock(n Node) (string, error) {
	switch n.Type {
	case "paragraph":
		return renderParagraph(n), nil
	case "heading":
		return renderHeading(n), nil
	case "blockquote":
		return renderBlockquote(n)
	case "bulletList", "orderedList", "taskList":
		return renderList(n)
	case "codeBlock":
		return renderCodeBlock(n), nil
	case "horizontalRule":
		return "---", nil
	case "image":
		return renderImage(n), nil
	case "table":
		return renderTable(n)
	case "text":
		return renderInline([]Node{n}), nil
	default:
		return renderUnknownBlock(n), nil
	}
}

// renderParagraph escapes every line of a paragraph, not only its first: a line after a break would otherwise read back
// as a list, a quote, a rule or the underline of a heading.
func renderParagraph(n Node) string {
	lines := strings.Split(renderInline(n.Content), "\n")
	for i, line := range lines {
		switch {
		case line == "  " && i < len(lines)-1:
			// A line holding only its own break is a backslash, since a blank one ends the paragraph.
			lines[i] = "\\"
		case i > 0 && (strings.HasPrefix(line, "=") || tableDelimiterRow.MatchString(line)):
			lines[i] = "\\" + line
		default:
			lines[i] = escapeBlockStart(line)
		}
	}
	return strings.Join(lines, "\n")
}

func renderHeading(n Node) string {
	level := 1
	if l, ok := n.Attrs["level"].(float64); ok {
		level = int(l)
	}
	if level < 1 || level > 6 {
		level = 1
	}
	// A heading is one line, so its break is written as the tag the reader takes for one.
	text := strings.ReplaceAll(strings.ReplaceAll(renderInline(n.Content), "  \n", "<br>"), "\n", " ")
	return strings.Repeat("#", level) + " " + text
}

func renderBlockquote(n Node) (string, error) {
	rendered, err := renderBlocks(n.Content)
	if err != nil {
		return "", err
	}
	return "> " + strings.ReplaceAll(rendered, "\n", "\n> "), nil
}

// renderBlocks writes the blocks of a quote or a list item, a blank line between two that would otherwise read as one.
func renderBlocks(nodes []Node) (string, error) {
	var b strings.Builder
	for i, n := range nodes {
		rendered, err := renderBlock(n)
		if err != nil {
			return "", err
		}
		if i > 0 {
			b.WriteString("\n")
		}
		if i > 0 && !startsUnaided(n, nodes[i-1]) {
			b.WriteString("\n")
		}
		b.WriteString(rendered)
	}
	return b.String(), nil
}

// startsUnaided reports a block that needs no blank line to begin: after text, a list opening with an empty item or a
// number other than 1 does need one.
func startsUnaided(n, prev Node) bool {
	switch n.Type {
	case "codeBlock", "heading":
		return true
	case "blockquote":
		return prev.Type != "blockquote"
	case "bulletList", "orderedList", "taskList":
		start, numbered := n.Attrs["start"].(float64)
		return strings.HasSuffix(prev.Type, "List") || (!numbered || start == 1) && (n.Type == "taskList" || len(n.Content) > 0 && !opensEmpty(n.Content[0]))
	}
	return false
}

func opensEmpty(item Node) bool {
	return len(item.Content) == 0 || item.Content[0].Type != "paragraph" || len(item.Content[0].Content) == 0
}

func renderList(n Node) (string, error) {
	start := 1
	if n.Type == "orderedList" {
		if s, ok := n.Attrs["start"].(float64); ok {
			start = int(s)
		}
	}
	var items []string
	for i, item := range n.Content {
		marker := "- "
		if n.Type == "orderedList" {
			marker = fmt.Sprintf("%d. ", start+i)
		}
		if n.Type == "taskList" {
			marker = taskMarker(item)
		}
		rendered, err := renderListItem(item, marker)
		if err != nil {
			return "", err
		}
		items = append(items, rendered)
	}
	return strings.Join(items, "\n"), nil
}

func taskMarker(item Node) string {
	if checked, _ := item.Attrs["checked"].(bool); checked {
		return "- [x] "
	}
	return "- [ ] "
}

func renderCodeBlock(n Node) string {
	lang, _ := n.Attrs["language"].(string)
	var code strings.Builder
	for _, c := range n.Content {
		if c.Type == "text" {
			code.WriteString(c.Text)
		}
	}
	fence := strings.Repeat("`", max(3, longestBackticks(code.String())+1))
	return fence + lang + "\n" + code.String() + "\n" + fence
}

func renderImage(n Node) string {
	src, _ := n.Attrs["src"].(string)
	alt, _ := n.Attrs["alt"].(string)
	title, _ := n.Attrs["title"].(string)
	if title != "" {
		return "![" + escapeMarkdownText(alt) + "](" + linkTarget(src) + " \"" + escapeQuoted(title) + "\")"
	}
	return "![" + escapeMarkdownText(alt) + "](" + linkTarget(src) + ")"
}

// linkTarget is an address as markdown reads it back: one with a space or an open bracket would end early, so it is
// wrapped in angle brackets.
func linkTarget(href string) string {
	if strings.ContainsAny(href, " \t\n<>") || strings.Count(href, "(") != strings.Count(href, ")") {
		return "<" + strings.NewReplacer("<", "\\<", ">", "\\>", "\n", "%0A").Replace(escapeQuoted(href)) + ">"
	}
	return escapeQuoted(href)
}

// escapeQuoted keeps a backslash, a quote mark and an entity in an address or a title as the characters they are.
func escapeQuoted(s string) string {
	var b strings.Builder
	for i := range len(s) {
		if s[i] == '\\' || s[i] == '"' || s[i] == '&' && entityRef.MatchString(s[i:]) {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// renderUnknownBlock renders an unrecognized node's text content so nothing is lost.
func renderUnknownBlock(n Node) string {
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(renderInline([]Node{c}))
	}
	return b.String()
}

// renderTable writes a GFM table as the editor does: a blank header when the first row has none, one line per cell.
func renderTable(n Node) (string, error) {
	var rows [][]string
	aligns := []string{}
	hasHeader := false
	for r, row := range n.Content {
		var cells []string
		for c, cell := range row.Content {
			text, err := renderTableCell(cell)
			if err != nil {
				return "", err
			}
			cells = append(cells, text)
			if c >= len(aligns) {
				aligns = append(aligns, "")
			}
			if align, _ := cell.Attrs["align"].(string); aligns[c] == "" {
				aligns[c] = align
			}
			if r == 0 && cell.Type == "tableHeader" {
				hasHeader = true
			}
		}
		rows = append(rows, cells)
	}
	if len(aligns) == 0 {
		return "", nil
	}
	header := make([]string, len(aligns))
	body := rows
	if hasHeader {
		copy(header, rows[0])
		body = rows[1:]
	}
	delimiter := make([]string, len(aligns))
	for i, align := range aligns {
		delimiter[i] = "---"
		if d, ok := tableDelimiters[align]; ok {
			delimiter[i] = d
		}
	}
	lines := []string{tableLine(header, len(aligns)), tableLine(delimiter, len(aligns))}
	for _, cells := range body {
		lines = append(lines, tableLine(cells, len(aligns)))
	}
	return strings.Join(lines, "\n"), nil
}

var tableDelimiters = map[string]string{"left": ":---", "center": ":---:", "right": "---:"}

var (
	cellLineBreak = regexp.MustCompile(`[ \t]*\r?\n[ \t]*`)
	// breakLine is the line renderParagraph writes for a break with nothing on it.
	breakLine = regexp.MustCompile(`(?m)^\\$`)
	// tableDelimiterRow turns the line above it into a table's header.
	tableDelimiterRow = regexp.MustCompile(`^[|:-][|: \t-]*$`)
)

func renderTableCell(cell Node) (string, error) {
	var parts []string
	for _, block := range cell.Content {
		rendered, err := renderBlock(block)
		if err != nil {
			return "", err
		}
		parts = append(parts, rendered)
	}
	text := cellLineBreak.ReplaceAllString(breakLine.ReplaceAllString(strings.Join(parts, "\n"), ""), "<br>")
	return strings.ReplaceAll(strings.Join(strings.Fields(text), " "), "|", `\|`), nil
}

func tableLine(cells []string, width int) string {
	padded := make([]string, width)
	copy(padded, cells)
	return "| " + strings.Join(padded, " | ") + " |"
}

func renderListItem(item Node, marker string) (string, error) {
	content := item.Content
	if opensEmpty(item) && len(content) > 0 && content[0].Type != "paragraph" {
		content = append([]Node{{Type: "paragraph"}}, content...)
	}
	if len(content) == 0 {
		return marker, nil
	}
	// A blank line after a bare marker ends the item, so what follows an empty first line sits right under it.
	first, rest := renderParagraph(content[0]), content[1:]
	if first == "" && item.Type != "taskItem" {
		nested, err := renderBlocks(rest)
		if err != nil || len(rest) == 0 {
			return marker, err
		}
		return marker + indentLines("\n"+nested, marker), nil
	}
	rendered, err := renderBlocks(content)
	if err != nil {
		return "", err
	}
	return marker + indentLines(rendered, marker), nil
}

// indentLines sets the lines after the first at the item's content column: "1. " is three wide, while "[ ]" of a task
// is content.
func indentLines(text, marker string) string {
	indent := strings.Repeat(" ", strings.Index(marker, " ")+1)
	lines := strings.Split(text, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = indent + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// renderInline renders inline nodes, keeping shared mark delimiters open across runs so nested emphasis round-trips.
func renderInline(nodes []Node) string {
	var b strings.Builder
	var open []Mark
	for _, n := range nodes {
		switch n.Type {
		case "hardBreak":
			closeMarks(&b, open, nil)
			open = nil
			b.WriteString("  \n")
		case "mention":
			kind, _ := n.Attrs["type"].(string)
			id, _ := n.Attrs["id"].(string)
			label, _ := n.Attrs["label"].(string)
			href := MentionHref(kind, id)
			if href == "" {
				continue
			}
			closeMarks(&b, open, nil)
			open = nil
			b.WriteString("[" + escapeMarkdownText(mentionMarkdownLabel(kind, label)) + "](" + href + ")")
		case "text":
			open = renderTextRun(&b, n.Text, n.Marks, open)
		case "horizontalRule":
			closeMarks(&b, open, nil)
			open = nil
			b.WriteString("\n\n---\n\n")
		default:
			rendered, err := renderBlock(n)
			if err == nil {
				closeMarks(&b, open, nil)
				open = nil
				b.WriteString(rendered)
			}
		}
	}
	closeMarks(&b, open, nil)
	return b.String()
}

// renderTextRun writes one text run, closing ended marks and opening new ones, keeping the shared prefix open.
func renderTextRun(b *strings.Builder, text string, marks []Mark, open []Mark) []Mark {
	outer := slices.DeleteFunc(cloneMarks(marks), func(m Mark) bool { return m.Type == "code" })
	text = runText(text, len(outer) < len(marks))
	marks = outer
	shared := sharedMarks(open, marks)

	closeMarks(b, open, shared)
	openNewMarks(b, marks, shared)
	b.WriteString(text)
	return cloneMarks(marks)
}

// runText writes code as a literal span, since code spans take no backslash escapes, and escapes prose.
func runText(text string, code bool) string {
	if code {
		return codeSpan(text)
	}
	return escapeMarkdownText(text)
}

// codeSpan fences text with a backtick run it does not contain, padded so a reader strips back to the exact text.
func codeSpan(text string) string {
	fence := strings.Repeat("`", longestBackticks(text)+1)
	edgeSpaces := len(text) > 1 && text[0] == ' ' && text[len(text)-1] == ' ' && strings.Trim(text, " ") != ""
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") || edgeSpaces {
		text = " " + text + " "
	}
	return fence + text + fence
}

func longestBackticks(text string) int {
	longest, run := 0, 0
	for _, r := range text {
		run++
		if r != '`' {
			run = 0
		}
		longest = max(longest, run)
	}
	return longest
}

func sharedMarks(a, b []Mark) []Mark {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	var shared []Mark
	for i := 0; i < n; i++ {
		if a[i].Type != b[i].Type || fmt.Sprint(a[i].Attrs) != fmt.Sprint(b[i].Attrs) {
			break
		}
		shared = append(shared, a[i])
	}
	return shared
}

func closeMarks(b *strings.Builder, open, keep []Mark) {
	keepCount := len(keep)
	for i := len(open) - 1; i >= keepCount; i-- {
		b.WriteString(markDelimiter(open[i], false))
	}
}

func openNewMarks(b *strings.Builder, marks, already []Mark) {
	for i := len(already); i < len(marks); i++ {
		b.WriteString(markDelimiter(marks[i], true))
	}
}

func markDelimiter(m Mark, open bool) string {
	switch m.Type {
	case "bold":
		return "**"
	case "italic":
		return "*"
	case "strike":
		return "~~"
	case "link":
		if open {
			return "["
		}
		href, _ := m.Attrs["href"].(string)
		return "](" + linkTarget(href) + ")"
	}
	return ""
}

var (
	orderedMarkerStart = regexp.MustCompile(`^(\d{1,9})([.)])`)
	indentEntities     = strings.NewReplacer(" ", "&#32;", "\t", "&#9;")
	// entityRef matches what CommonMark reads as an entity or numeric character reference.
	entityRef = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)
)

// escapeBlockStart keeps a paragraph's own text from opening another block: a leading ">", "-", "+" or "<", or a number
// and its dot or bracket, would read back as a quote, list or HTML, and a leading indent as code or nothing. Marks begin
// with another character.
func escapeBlockStart(s string) string {
	if s == "" {
		return s
	}
	if n := len(s) - len(strings.TrimLeft(s, " \t")); n > 0 {
		return indentEntities.Replace(s[:n]) + s[n:]
	}
	if strings.ContainsRune(">-+<", rune(s[0])) {
		return "\\" + s
	}
	return orderedMarkerStart.ReplaceAllString(s, `$1\$2`)
}

func escapeMarkdownText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\', '*', '_', '`', '[', ']', '#', '~':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '&':
			if entityRef.MatchString(s[i:]) {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
