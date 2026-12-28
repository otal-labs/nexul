package richtext

import (
	"errors"
	"slices"

	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// errUnknownPart is what the web editor says over such a text too (web/src/components/doc/UnknownPartNotice.tsx).
var errUnknownPart = errors.New("this version of Nexul can't edit this text: a part of it comes from a newer version or another program")

// nodeTypes and markTypes are what this version reads and writes, the web editor's own.
var (
	nodeTypes = []string{
		"paragraph", "heading", "blockquote", "bulletList", "orderedList", "taskList", "listItem", "taskItem", "codeBlock", "horizontalRule",
		"image", "table", "tableRow", "tableHeader", "tableCell", "text", "mention", "hardBreak",
	}
	markTypes = []string{"bold", "italic", "strike", "underline", "link", "code"}
)

// Edited is body's markdown with edits applied. A body holding a part this version doesn't know is refused: markdown has only
// the words of one, so whatever else it says would be gone.
func Edited(body string, edits []textedit.Edit) (string, error) {
	if doc, err := UnmarshalJSON(body); err == nil && slices.ContainsFunc(doc.Content, unknown) {
		return "", errUnknownPart
	}
	return textedit.Apply(ToMarkdown(body), edits)
}

func unknown(n Node) bool {
	return !slices.Contains(nodeTypes, n.Type) || slices.ContainsFunc(n.Marks, func(m Mark) bool { return !slices.Contains(markTypes, m.Type) }) ||
		slices.ContainsFunc(n.Content, unknown)
}
