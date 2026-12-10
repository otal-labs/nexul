package imports

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// adfNode is one node of an Atlassian Document Format tree, the rich text Jira Cloud keeps descriptions and comments in.
type adfNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []adfNode      `json:"marks"`
	Content []adfNode      `json:"content"`
}

// adfMarkdown converts a document conservatively: paragraphs, headings, lists, quotes, code and links become markdown,
// a mention its name as plain text, and any other node its plain text; "" for none or one it cannot read.
func adfMarkdown(raw json.RawMessage) string {
	var doc adfNode
	if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	return strings.TrimSpace(adfBlocks(doc.Content))
}

func adfBlocks(nodes []adfNode) string {
	var out []string
	for _, n := range nodes {
		if b := adfBlock(n); strings.TrimSpace(b) != "" {
			out = append(out, b)
		}
	}
	return strings.Join(out, "\n\n")
}

func adfBlock(n adfNode) string {
	switch n.Type {
	case "paragraph":
		return adfInline(n.Content)
	case "heading":
		level := min(max(adfInt(n.Attrs["level"], 1), 1), 6)
		return strings.Repeat("#", level) + " " + adfInline(n.Content)
	case "bulletList", "orderedList":
		return adfList(n)
	case "codeBlock":
		code := adfText(n.Content)
		fence := strings.Repeat("`", max(3, longestRun(code, '`')+1))
		lang, _ := n.Attrs["language"].(string)
		return fence + strings.TrimSpace(lang) + "\n" + code + "\n" + fence
	case "blockquote":
		return "> " + strings.ReplaceAll(adfBlocks(n.Content), "\n", "\n> ")
	case "rule":
		return "---"
	}
	// A container such as a panel or a table keeps its blocks; an inline node met here is a line of its own.
	if len(n.Content) > 0 && n.Content[0].Type != "text" {
		return adfBlocks(n.Content)
	}
	return adfInline([]adfNode{n})
}

// adfList is a list's items, each item's later lines indented under its marker so nested lists stay nested.
func adfList(n adfNode) string {
	start := adfInt(n.Attrs["order"], 1)
	lines := make([]string, 0, len(n.Content))
	for i, item := range n.Content {
		marker := "- "
		if n.Type == "orderedList" {
			marker = fmt.Sprintf("%d. ", start+i)
		}
		var parts []string
		for _, b := range item.Content {
			parts = append(parts, adfBlock(b))
		}
		body := strings.Join(parts, "\n")
		lines = append(lines, marker+strings.ReplaceAll(body, "\n", "\n"+strings.Repeat(" ", len(marker))))
	}
	return strings.Join(lines, "\n")
}

func adfInline(nodes []adfNode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			b.WriteString(adfMarked(n))
		case "hardBreak":
			b.WriteString("\n")
		case "mention":
			b.WriteString(strings.TrimPrefix(adfAttr(n, "text"), "@"))
		default:
			b.WriteString(adfPlain(n))
		}
	}
	return b.String()
}

// adfMarked is a text node with its marks; a link keeps only a web or mail address, anything else is its text.
func adfMarked(n adfNode) string {
	t := n.Text
	href := ""
	for _, m := range n.Marks {
		if m.Type == "code" {
			fence := strings.Repeat("`", longestRun(t, '`')+1)
			t = fence + t + fence
		}
	}
	for _, m := range n.Marks {
		switch m.Type {
		case "strong":
			t = "**" + t + "**"
		case "em":
			t = "_" + t + "_"
		case "strike":
			t = "~~" + t + "~~"
		case "link":
			href = adfAttr(m, "href")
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
	if t := cmp.Or(adfAttr(n, "text"), adfAttr(n, "url")); t != "" {
		return t
	}
	if n.Text != "" {
		return n.Text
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
