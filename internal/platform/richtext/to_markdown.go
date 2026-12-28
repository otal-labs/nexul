package richtext

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DocToMarkdown renders a parsed document as markdown.
func DocToMarkdown(doc *Doc) string {
	return strings.Join(renderEach(upgradeChecklists(unnested(nil, doc.Content, 0, false))), "\n\n")
}

// renderEach renders blocks that follow one another. Of two lists of a kind side by side one takes the other marker, since
// a reader joins them otherwise, and the second goes on counting where the first ended.
func renderEach(nodes []Node) []string {
	blocks := make([]string, len(nodes))
	other := false
	for i, n := range nodes {
		other = i > 0 && nodes[i-1].Type == n.Type && !other
		if other && strings.HasSuffix(n.Type, "List") {
			blocks[i] = renderList(n, "* ", "%d) ")
			continue
		}
		blocks[i] = renderBlock(n)
	}
	return blocks
}

func renderBlock(n Node) string {
	switch n.Type {
	case "paragraph":
		return renderParagraph(n)
	case "heading":
		return renderHeading(n)
	case "blockquote":
		return renderBlockquote(n)
	case "bulletList", "orderedList", "taskList":
		return renderList(n, "- ", "%d. ")
	case "codeBlock":
		return renderCodeBlock(n)
	case "horizontalRule":
		return "---"
	case "image":
		return renderImage(n)
	case "table":
		return renderTable(n)
	case "text":
		return renderInline([]Node{n})
	default:
		return renderUnknownBlock(n)
	}
}

// renderParagraph escapes every line of a paragraph, not only its first: a line after a break would otherwise read back
// as a list, a quote, a rule or the underline of a heading.
func renderParagraph(n Node) string {
	content := n.Content
	for len(content) > 0 && content[len(content)-1].Type == "hardBreak" {
		content = content[:len(content)-1]
	}
	lines := strings.Split(renderInline(content), "\n")
	for i, line := range lines {
		switch {
		case strings.TrimSpace(line) == "" && strings.HasSuffix(line, "  ") && i < len(lines)-1:
			// A line holding only its own break ends in a backslash, since a blank one ends the paragraph.
			lines[i] = indentEntities.Replace(strings.TrimSuffix(line, "  ")) + "\\"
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

func renderBlockquote(n Node) string {
	return "> " + strings.ReplaceAll(renderBlocks(n.Content), "\n", "\n> ")
}

// renderBlocks writes the blocks of a quote or a list item, a blank line between two that would otherwise read as one.
func renderBlocks(nodes []Node) string {
	var b strings.Builder
	for i, block := range renderEach(nodes) {
		if i > 0 {
			b.WriteString("\n")
		}
		if i > 0 && !startsUnaided(nodes[i], nodes[i-1]) {
			b.WriteString("\n")
		}
		b.WriteString(block)
	}
	return b.String()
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

func renderList(n Node, bullet, number string) string {
	start := 1
	if n.Type == "orderedList" {
		if s, ok := n.Attrs["start"].(float64); ok {
			start = int(s)
		}
	}
	var items []string
	for i, item := range n.Content {
		marker := bullet
		if n.Type == "orderedList" {
			marker = fmt.Sprintf(number, start+i)
		}
		if n.Type == "taskList" {
			marker += taskBox(item)
		}
		items = append(items, renderListItem(item, marker))
	}
	return strings.Join(items, "\n")
}

func taskBox(item Node) string {
	if checked, _ := item.Attrs["checked"].(bool); checked {
		return "[x] "
	}
	return "[ ] "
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
func renderTable(n Node) string {
	var rows [][]string
	aligns := []string{}
	hasHeader := false
	for r, row := range n.Content {
		var cells []string
		for c, cell := range row.Content {
			cells = append(cells, renderTableCell(cell))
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
		return ""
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
		// A reader fills up a short row itself, and doing it here wrote a cell for every row and column.
		lines = append(lines, tableLine(cells, len(cells)))
	}
	return strings.Join(lines, "\n")
}

var tableDelimiters = map[string]string{"left": ":---", "center": ":---:", "right": "---:"}

var (
	cellLineBreak = regexp.MustCompile(`[ \t]*\r?\n[ \t]*`)
	// breakLine is the line renderParagraph writes for a break with nothing on it.
	breakLine = regexp.MustCompile(`(?m)^((?:&#32;|&#9;)*)\\$`)
	// tableDelimiterRow turns the line above it into a table's header.
	tableDelimiterRow = regexp.MustCompile(`^[|:-][|: \t-]*$`)
)

func renderTableCell(cell Node) string {
	var parts []string
	for _, block := range cell.Content {
		parts = append(parts, renderBlock(block))
	}
	text := cellLineBreak.ReplaceAllString(breakLine.ReplaceAllString(strings.Join(parts, "\n"), "$1"), "<br>")
	return strings.ReplaceAll(strings.TrimSpace(text), "|", `\|`)
}

func tableLine(cells []string, width int) string {
	padded := make([]string, width)
	copy(padded, cells)
	return "| " + strings.Join(padded, " | ") + " |"
}

func renderListItem(item Node, marker string) string {
	content := item.Content
	if opensEmpty(item) && len(content) > 0 && content[0].Type != "paragraph" {
		content = append([]Node{{Type: "paragraph"}}, content...)
	}
	if len(content) == 0 {
		return marker
	}
	// A blank line after a bare marker ends the item, so what follows an empty first line sits right under it.
	first, rest := renderParagraph(content[0]), content[1:]
	if first == "" && item.Type != "taskItem" {
		if len(rest) == 0 {
			return marker
		}
		return marker + indentLines("\n"+renderBlocks(rest), marker)
	}
	return marker + indentLines(renderBlocks(content), marker)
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
	var w inlineWriter
	for _, n := range spacesOutsideMarks(nodes) {
		switch n.Type {
		case "hardBreak":
			w.close(nil)
			w.text("  \n")
		case "mention":
			kind, _ := n.Attrs["type"].(string)
			id, _ := n.Attrs["id"].(string)
			label, _ := n.Attrs["label"].(string)
			href := MentionHref(kind, id)
			if href == "" {
				continue
			}
			w.close(nil)
			w.text("[" + escapeMarkdownText(mentionMarkdownLabel(kind, label)) + "](" + href + ")")
		case "text":
			w.run(n.Text, n.Marks)
		case "horizontalRule":
			w.close(nil)
			w.text("\n\n---\n\n")
		default:
			w.close(nil)
			w.text(renderBlock(n))
		}
	}
	w.close(nil)
	w.flush("")
	return w.b.String()
}

// emphasis marks are read by what stands beside their delimiters; a link's bracket and <u> are not.
func isEmphasis(m Mark) bool {
	return m.Type == "bold" || m.Type == "italic" || m.Type == "strike"
}

// spacesOutsideMarks moves the spaces at the edges of an emphasis out of it, since "**a **b" reads as asterisks.
func spacesOutsideMarks(nodes []Node) []Node {
	out := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		if n.Type != "text" || hasMark(n.Marks, "code") || !slices.ContainsFunc(n.Marks, isEmphasis) {
			out = append(out, n)
			continue
		}
		start := len(n.Text) - len(strings.TrimLeftFunc(n.Text, unicode.IsSpace))
		end := max(start, len(strings.TrimRightFunc(n.Text, unicode.IsSpace)))
		for _, part := range []string{n.Text[:start], n.Text[start:end], n.Text[end:]} {
			if part != "" {
				out = append(out, Node{Type: "text", Text: part, Marks: n.Marks})
			}
		}
	}
	for i := 0; i < len(out); i++ {
		end := i
		for end < len(out) && isSpaces(out[end]) {
			end++
		}
		if end > i {
			unmarkSpaces(out, i, end)
			i = end
		}
	}
	return out
}

// unmarkSpaces leaves the spaces in nodes[start:end] only the emphasis open on both sides of them and around every one.
func unmarkSpaces(nodes []Node, start, end int) {
	var around []Mark
	if start > 0 && end < len(nodes) && nodes[start-1].Type == "text" && nodes[end].Type == "text" {
		around = sharedMarks(nodes[start-1].Marks, nodes[end].Marks)
	}
	spaces := nodes[start:end]
	for _, n := range spaces {
		around = sharedMarks(around, n.Marks)
	}
	for i := range spaces {
		spaces[i].Marks = slices.DeleteFunc(slices.Clone(spaces[i].Marks), func(m Mark) bool { return isEmphasis(m) && !hasMark(around, m.Type) })
	}
}

// isSpaces reports a run of nothing but spaces; in code they are text.
func isSpaces(n Node) bool {
	return n.Type == "text" && strings.TrimSpace(n.Text) == "" && !hasMark(n.Marks, "code")
}

func hasMark(marks []Mark, kind string) bool {
	return slices.ContainsFunc(marks, func(m Mark) bool { return m.Type == kind })
}

// inlineWriter writes runs of text and the delimiters between them. A run waits as the tail until what follows it is
// known, as the characters on both sides of a delimiter decide whether it reads as emphasis.
type inlineWriter struct {
	b    strings.Builder
	tail string
	// open are the marks around the next text; delims are the characters those around the tail were opened with.
	open    []Mark
	delims  []string
	closers string
	// tripled is whether the asterisks open began as a run of three.
	tripled bool
}

func (w *inlineWriter) run(text string, marks []Mark) {
	if text == "" {
		return
	}
	// Of the rest only marks markdown has: one from another version of the editor writes nothing around the text.
	outer := slices.DeleteFunc(slices.Clone(marks), func(m Mark) bool { return m.Type == "code" || openingDelimiter(m) == "" })
	w.close(sharedMarks(w.open, outer))
	w.open = outer
	w.text(runText(text, hasMark(marks, "code"), hasMark(outer, "link")))
}

// close ends the open marks after the ones kept.
func (w *inlineWriter) close(keep []Mark) {
	for i := len(w.open) - 1; i >= len(keep); i-- {
		w.closers += closingDelimiter(w.open[i], w.delims[i])
	}
	w.open, w.delims = w.open[:len(keep)], w.delims[:len(keep)]
}

// text writes the tail and the delimiters between it and text, which becomes the tail.
func (w *inlineWriter) text(text string) {
	before, _ := utf8.DecodeLastRuneInString(w.tail)
	var fresh []string
	for _, m := range w.open[len(w.delims):] {
		fresh = append(fresh, openingDelimiter(m))
	}
	before, text = w.besideLetters(before, fresh, text)
	if w.closers != "" || isMarkup(before) || w.tripled {
		w.apart(fresh)
	}
	openers := strings.Join(fresh, "")
	// An exclamation mark right before a link would make it an image.
	if tail, ok := strings.CutSuffix(w.tail, "!"); ok && strings.HasPrefix(w.closers+openers+text, "[") {
		w.tail = tail + `\!`
	}
	w.flush(openers)
	w.tripled = strings.Contains(openers, "***") || w.tripled && strings.Contains(strings.Join(w.delims, ""), "*")
	w.tail, w.delims = text, append(w.delims, fresh...)
}

// besideLetters writes a letter that would keep the delimiters between the tail and text from being read as emphasis as its
// character reference, and returns what the tail then ends in, and text.
func (w *inlineWriter) besideLetters(before rune, fresh []string, text string) (last rune, next string) {
	after, size := utf8.DecodeRuneInString(text)
	// Emphasis opens or closes beside punctuation only when what is on its other side is no letter, so a letter there is
	// written as its character reference, which starts and ends as punctuation.
	if w.closers == "" && len(fresh) > 0 && isLetter(before) && w.needsPunctuation(fresh, after) {
		w.tail = w.tail[:len(w.tail)-utf8.RuneLen(before)] + characterRef(before)
		before = ';'
	}
	if len(fresh) == 0 && w.closers != "" && isLetter(after) && closesBesidePunctuation(w.closers, before) {
		text = characterRef(after) + text[size:]
	}
	return before, text
}

// needsPunctuation reports openers that, right after a letter, would not open before text: punctuation is what they stand
// before, or they are asterisks and what is left of a run of three takes any between two letters for its end.
func (w *inlineWriter) needsPunctuation(openers []string, text rune) bool {
	return isMarkup(charAfterOpener(strings.Join(openers, ""), text)) || w.tripled && strings.HasPrefix(openers[0], "*")
}

// apart writes openers with underscores where asterisks right after punctuation could close a mark still open, or join
// the ones that just closed; they mean the same and do neither. Right after underscores the asterisks do that.
func (w *inlineWriter) apart(openers []string) {
	around := strings.Join(w.delims, "")
	joined := strings.HasSuffix(w.closers, "_") && strings.HasPrefix(strings.Join(openers, ""), "*")
	if joined || !strings.Contains(w.closers+around, "*") || strings.Contains(around, "_") {
		return
	}
	for i := range openers {
		openers[i] = strings.ReplaceAll(openers[i], "*", "_")
	}
}

// flush writes the tail and the delimiters after it.
func (w *inlineWriter) flush(openers string) {
	// The reader takes no "~~" right after a tilde, an escaped one included.
	if tail, tilde := strings.CutSuffix(w.tail, `\~`); tilde && strings.HasPrefix(w.closers+openers, "~") {
		w.tail = tail + characterRef('~')
	}
	w.b.WriteString(w.tail + w.closers + openers)
	w.closers, w.tail = "", ""
}

// charAfterOpener is what stands right inside the outermost emphasis of openers, before the text; a link's bracket or a
// tag outside it is punctuation already, so nothing before it matters.
func charAfterOpener(openers string, text rune) rune {
	first := openers[0]
	if !strings.ContainsRune("*_~", rune(first)) {
		return 'a'
	}
	if rest := strings.TrimLeft(openers, string(first)); rest != "" {
		return rune(rest[0])
	}
	return text
}

// closesBesidePunctuation reports closers whose outermost emphasis has punctuation, text's or an inner delimiter's, right
// inside it. An underscore closes beside no letter at all.
func closesBesidePunctuation(closers string, text rune) bool {
	last := closers[len(closers)-1]
	if !strings.ContainsRune("*_~", rune(last)) {
		return false
	}
	return last == '_' || isMarkup(text) || strings.TrimRight(closers, string(last)) != ""
}

func isMarkup(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

func isLetter(r rune) bool { return !isMarkup(r) && !unicode.IsSpace(r) }

func characterRef(r rune) string { return fmt.Sprintf("&#%d;", r) }

// bareAddress is an address written in text with no link on it.
var bareAddress = regexp.MustCompile(`https?://[^\s<>]+`)

// runText writes code as a literal span, since code spans take no backslash escapes, and escapes prose. An address the
// escapes would cut short stands in angle brackets, which take none either.
func runText(text string, code, linked bool) string {
	if code {
		return codeSpan(text)
	}
	if linked {
		return escapeMarkdownText(text)
	}
	var b strings.Builder
	written := 0
	for _, at := range bareAddress.FindAllStringIndex(text, -1) {
		address := strings.TrimRight(text[at[0]:at[1]], ".,;:!?'\")*_~")
		if escapeMarkdownText(address) == address {
			continue
		}
		b.WriteString(escapeMarkdownText(text[written:at[0]]) + "<" + address + ">")
		written = at[0] + len(address)
	}
	b.WriteString(escapeMarkdownText(text[written:]))
	return b.String()
}

// codeSpan fences text with a backtick run it does not contain, padded so a reader strips back to the exact text.
func codeSpan(text string) string {
	text = strings.ReplaceAll(text, "\n", " ")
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
	n := 0
	for n < min(len(a), len(b)) && sameMark(a[n], b[n]) {
		n++
	}
	return a[:n:n]
}

func openingDelimiter(m Mark) string {
	switch m.Type {
	case "bold":
		return "**"
	case "italic":
		return "*"
	case "strike":
		return "~~"
	case "underline":
		return "<u>"
	case "link":
		return "["
	}
	return ""
}

func closingDelimiter(m Mark, opened string) string {
	switch m.Type {
	case "underline":
		return "</u>"
	case "link":
		href, _ := m.Attrs["href"].(string)
		return "](" + linkTarget(href) + ")"
	}
	return opened
}

var (
	orderedMarkerStart = regexp.MustCompile(`^(\d{1,9})([.)])`)
	indentEntities     = strings.NewReplacer(" ", "&#32;", "\t", "&#9;")
	// entityRef matches what CommonMark reads as an entity or numeric character reference.
	entityRef = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)
	tagStart  = regexp.MustCompile(`^<[A-Za-z/!?]`)
	htmlTag   = regexp.MustCompile(`^<[A-Za-z/!?][^<>]*>`)
	// readTag is a tag the reader takes for a mark, a break or a link instead of text.
	readTag = regexp.MustCompile(`(?i)^<(?:/?u|br\s*/?|[a-z][a-z0-9+.-]{1,31}:[^\s]*|[^\s]+@[^\s]+)>$`)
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
	// What an underline or a bare address begins with is no text of the paragraph's.
	if strings.ContainsRune(">-+<", rune(s[0])) && !strings.HasPrefix(s, "<u>") && !strings.HasPrefix(s, "<http") {
		return "\\" + s
	}
	return orderedMarkerStart.ReplaceAllString(s, `$1\$2`)
}

// plainTag reports a "<" that reads back as the text it is: before no name, or a whole tag that means nothing and holds
// nothing to escape, since a tag's own characters take no escapes.
func plainTag(s string) bool {
	if len(s) > 1 && !tagStart.MatchString(s) {
		return true
	}
	tag := htmlTag.FindString(s)
	return tag != "" && !strings.ContainsAny(tag, "\\*_`[]#~&") && !readTag.MatchString(tag)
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
		case '<':
			if !plainTag(s[i:]) {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// InlineMarkdown writes text nodes and line breaks as markdown, joining the equal neighbours other tools leave and the editor never does.
func InlineMarkdown(nodes []Node) string { return renderInline(mergeAdjacentText(nodes)) }
