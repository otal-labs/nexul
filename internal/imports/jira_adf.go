package imports

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// adfNode is one node of an Atlassian Document Format tree, the rich text Jira Cloud keeps descriptions and comments in.
type adfNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []adfNode      `json:"marks"`
	Content []adfNode      `json:"content"`
}

// adfMarkdown converts a document conservatively: paragraphs, headings, lists, checklists, quotes, code and links become markdown,
// a mention its name as plain text, and any other node its plain text; "" for none or one it cannot read.
func adfMarkdown(raw json.RawMessage) string {
	var doc adfNode
	if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	return strings.TrimSpace(adfBlocks(doc.Content, 0))
}

// adfMaxNesting is how many quotes and lists deep a block keeps its markers: each level prefixes every line below it,
// so an unbounded depth costs depth times lines.
const adfMaxNesting = 8

// adfNests are the blocks each level of which prefixes its lines.
var adfNests = map[string]bool{"bulletList": true, "orderedList": true, "taskList": true, "blockquote": true}

func adfBlocks(nodes []adfNode, depth int) string {
	var out []string
	for _, n := range nodes {
		if b := adfBlock(n, depth); strings.TrimSpace(b) != "" {
			out = append(out, b)
		}
	}
	return strings.Join(out, "\n\n")
}

func adfBlock(n adfNode, depth int) string {
	if adfNests[n.Type] && depth >= adfMaxNesting {
		var parts []string
		for _, item := range n.Content {
			parts = append(parts, adfBlock(item, depth))
		}
		return strings.Join(parts, "\n")
	}
	switch n.Type {
	case "paragraph":
		return lineStart(adfInline(n.Content))
	case "heading":
		level := min(max(adfInt(n.Attrs["level"], 1), 1), 6)
		return strings.Repeat("#", level) + " " + strings.ReplaceAll(adfInline(n.Content), "\n", " ")
	case "bulletList", "orderedList":
		return adfList(n, depth+1)
	case "taskList":
		return adfTasks(n, depth+1)
	case "taskItem":
		return lineStart(adfInline(n.Content))
	case "codeBlock":
		code := adfText(n.Content)
		fence := strings.Repeat("`", max(3, longestRun(code, '`')+1))
		lang, _ := n.Attrs["language"].(string)
		return fence + strings.TrimSpace(lang) + "\n" + code + "\n" + fence
	case "blockquote":
		return "> " + strings.ReplaceAll(adfBlocks(n.Content, depth+1), "\n", "\n> ")
	case "rule":
		return "---"
	}
	// A container such as a panel or a table keeps its blocks; an inline node met here is a line of its own.
	if len(n.Content) > 0 && n.Content[0].Type != "text" {
		return adfBlocks(n.Content, depth)
	}
	return adfInline([]adfNode{n})
}

// adfList is a list's items, each item's later lines indented under its marker so nested lists stay nested.
func adfList(n adfNode, depth int) string {
	start := adfInt(n.Attrs["order"], 1)
	lines := make([]string, 0, len(n.Content))
	for i, item := range n.Content {
		marker := "- "
		if n.Type == "orderedList" {
			marker = fmt.Sprintf("%d. ", start+i)
		}
		var parts []string
		for _, b := range item.Content {
			parts = append(parts, adfBlock(b, depth))
		}
		body := strings.Join(parts, "\n")
		lines = append(lines, marker+strings.ReplaceAll(body, "\n", "\n"+strings.Repeat(" ", len(marker))))
	}
	return strings.Join(lines, "\n")
}

// adfTasks is a checklist with its ticks. A list inside one stands beside the item it belongs to, so it is indented under
// the line before it.
func adfTasks(n adfNode, depth int) string {
	var lines []string
	for _, item := range n.Content {
		if item.Type == "taskList" {
			nested := adfBlock(item, depth)
			if len(lines) > 0 {
				nested = "  " + strings.ReplaceAll(nested, "\n", "\n  ")
			}
			lines = append(lines, nested)
			continue
		}
		mark := " "
		if adfAttr(item, "state") == "DONE" {
			mark = "x"
		}
		lines = append(lines, strings.TrimRight("- ["+mark+"] "+strings.ReplaceAll(adfBlock(item, depth), "\n", "\n  "), " "))
	}
	return strings.Join(lines, "\n")
}

func adfInline(nodes []adfNode) string {
	var b strings.Builder
	for i, n := range nodes {
		switch n.Type {
		case "text":
			b.WriteString(adfMarked(n, adfInWord(b.String(), n, nodes[i+1:])))
		case "hardBreak":
			b.WriteString("\n")
		case "mention":
			b.WriteString(adfEscape(strings.TrimPrefix(adfAttr(n, "text"), "@")))
		default:
			b.WriteString(adfPlain(n))
		}
	}
	return b.String()
}

// adfAddress is an address in plain text, which the reader links as it stands and a backslash would cut short.
var adfAddress = regexp.MustCompile(`https?://[^\s<>]+`)

// adfEscape keeps text the characters it is, since Jira's holds no markdown: a tag, an asterisk or an underscore in it
// would else be read as markup and vanish.
func adfEscape(text string) string {
	var b strings.Builder
	at := 0
	for _, m := range adfAddress.FindAllStringIndex(text, -1) {
		b.WriteString(escapeMarkdown(text[at:m[0]]) + text[m[0]:m[1]])
		at = m[1]
	}
	return b.String() + escapeMarkdown(text[at:])
}

// adfInWord is whether a letter of plain text touches n on either side.
func adfInWord(before string, n adfNode, after []adfNode) bool {
	last, _ := utf8.DecodeLastRuneInString(before)
	next := rune(0)
	if len(after) > 0 && after[0].Type == "text" && len(after[0].Marks) == 0 {
		next, _ = utf8.DecodeRuneInString(after[0].Text)
	}
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	return letter(last) && strings.TrimLeft(n.Text, " ") == n.Text || letter(next) && strings.TrimRight(n.Text, " ") == n.Text
}

// adfMarked is a text node with its marks, each applied once, since a code fence around a fence doubles it, and the spaces
// at its ends outside them, where they still parse; a link keeps only a web or mail address, anything else is its text.
func adfMarked(n adfNode, inWord bool) string {
	core := strings.TrimSpace(n.Text)
	if core == "" {
		return n.Text
	}
	lead, trail, _ := strings.Cut(n.Text, core)
	return lead + adfMarkedCore(n, core, inWord) + trail
}

func adfMarkedCore(n adfNode, text string, inWord bool) string {
	t := adfEscape(text)
	href := ""
	marks := map[string]bool{}
	for _, m := range n.Marks {
		marks[m.Type] = true
		if m.Type == "link" {
			href = adfAttr(m, "href")
		}
	}
	if marks["code"] {
		fence := strings.Repeat("`", longestRun(text, '`')+1)
		if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
			text = " " + text + " "
		}
		t = fence + text + fence
	}
	// An underscore marks nothing inside a word, and an asterisk runs into those of bold text that touches it.
	em := "_"
	if inWord {
		em = "*"
	}
	for _, m := range [][2]string{{"strong", "**"}, {"em", em}, {"strike", "~~"}} {
		if marks[m[0]] {
			t = m[1] + t + m[1]
		}
	}
	u, err := url.Parse(href)
	if href == "" || err != nil || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "mailto") {
		return t
	}
	return "[" + t + "](" + strings.NewReplacer("(", "%28", ")", "%29", " ", "%20").Replace(href) + ")"
}

// adfPlain is a node's own text, from its attributes for a node such as an emoji, a status or a link card, else its
// children's.
func adfPlain(n adfNode) string {
	if t := cmp.Or(adfAttr(n, "text"), n.Text); t != "" {
		return adfEscape(t)
	}
	if u := adfAttr(n, "url"); u != "" {
		return u
	}
	return adfInline(n.Content)
}

// adfText is the raw text under nodes, for a code block.
func adfText(nodes []adfNode) string {
	var b strings.Builder
	for _, n := range nodes {
		b.WriteString(n.Text)
		b.WriteString(adfText(n.Content))
	}
	return b.String()
}

func adfAttr(n adfNode, key string) string {
	v, _ := n.Attrs[key].(string)
	return v
}

func adfInt(v any, fallback int) int {
	f, ok := v.(float64)
	if !ok {
		return fallback
	}
	return int(f)
}

// longestRun is the longest run of r in s, so a fence around s can be one longer.
func longestRun(s string, r rune) int {
	most, run := 0, 0
	for _, c := range s {
		run++
		if c != r {
			run = 0
		}
		most = max(most, run)
	}
	return most
}
