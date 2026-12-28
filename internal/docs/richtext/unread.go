package richtext

import (
	"encoding/json"
	"strings"
)

// unreadMark begins the JSON that stands in for a node this version has no way to show, here and in the web editor
// (unreadBlocks.ts). An edit leaves it in the document as code, so it says what it is.
const unreadMark = `{"unread":true,`

// asStored is n as the code that stands in for it.
func asStored(n Node) string {
	b, _ := json.Marshal(struct { //nolint:errcheck // what was read from JSON always encodes
		Unread bool `json:"unread"`
		Node
	}{true, n})
	return string(b)
}

// shownIn is each type of node this version renders, by what the type of the node it stands in has to end with.
var shownIn = map[string]string{
	"paragraph": "", "heading": "", "blockquote": "", "bulletList": "", "orderedList": "", "taskList": "", "codeBlock": "", "horizontalRule": "",
	"image": "", "table": "", "text": "", "mention": "", "hardBreak": "",
	"listItem": "List", "taskItem": "List", "tableRow": "table", "tableHeader": "tableRow", "tableCell": "tableRow",
}

// ToOutsideMarkdown is ToMarkdown for whoever reads a body without being let into the instance, such as on GitHub.
func ToOutsideMarkdown(body string) string {
	doc, err := UnmarshalJSON(body)
	if err != nil && !strings.Contains(body, unreadMark) {
		return body
	}
	if err != nil {
		doc = MarkdownToDoc(body)
	}
	doc.Content = ForStrangers(doc.Content)
	return DocToMarkdown(doc)
}

// ForStrangers is nodes with only the content left of each one this version can't show. What such a node says of its own, in
// attributes or a text, is anything: an email, a file's path, a private doc's address.
func ForStrangers(nodes []Node) []Node { return forStrangers(nodes, "") }

func forStrangers(nodes []Node, parent string) []Node {
	out := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		if in, shown := shownIn[n.Type]; !shown || !strings.HasSuffix(parent, in) {
			n = Node{Type: n.Type, Content: n.Content}
		}
		if parent == "codeBlock" && n.Type != "text" && n.Type != "hardBreak" {
			continue
		}
		if stored, whole := unread(codeOf(n)); whole {
			out = append(out, forStrangers([]Node{stored}, parent)...)
			continue
		}
		n.Text = cutUnread(n.Text)
		if n.Type == "text" && n.Text == "" {
			continue
		}
		n.Content = forStrangers(n.Content, n.Type)
		out = append(out, n)
	}
	return out
}

// codeOf is the text a run or a block of code holds.
func codeOf(n Node) string {
	if n.Type == "codeBlock" && len(n.Content) == 1 {
		return n.Content[0].Text
	}
	return n.Text
}

// unread is the node text stands in for, whole when it says nothing besides.
func unread(text string) (n Node, whole bool) {
	text = strings.TrimSpace(text)
	return n, strings.HasPrefix(text, unreadMark) && json.Unmarshal([]byte(text), &n) == nil
}

// cutUnread is text without the nodes other text stands around; one an edit broke takes the rest with it.
func cutUnread(text string) string {
	var b strings.Builder
	for {
		before, _, found := strings.Cut(text, unreadMark)
		b.WriteString(before)
		if !found {
			return b.String()
		}
		dec := json.NewDecoder(strings.NewReader(text[len(before):]))
		var n Node
		if dec.Decode(&n) != nil {
			return b.String()
		}
		text = text[len(before)+int(dec.InputOffset()):]
	}
}
