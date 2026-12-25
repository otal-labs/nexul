// Package richtext converts between the docs domain's canonical structured rich text (Tiptap JSON, ADR 0026) and CommonMark.
package richtext

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Doc is the root of a Tiptap document, the exact shape the web editor produces.
type Doc struct {
	Type    string `json:"type"`
	Content []Node `json:"content,omitempty"`
}

// Node is a single Tiptap node: a block, an inline text run, or a leaf.
type Node struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Marks   []Mark         `json:"marks,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []Node         `json:"content,omitempty"`
}

// Mark is a Tiptap mark applied to a text run (bold, italic, strike, ...).
type Mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// MarshalJSON serializes the document in its canonical compact form.
func MarshalJSON(doc *Doc) (string, error) {
	b, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("marshal richtext doc: %w", err)
	}
	return string(b), nil
}

// UnmarshalJSON parses a canonical document, tolerating either the {"type":"doc",...} form or a bare top-level array.
func UnmarshalJSON(body string) (*Doc, error) {
	var doc Doc
	if err := json.Unmarshal([]byte(body), &doc); err == nil && doc.Type == "doc" {
		return &doc, nil
	}
	var content []Node
	if err := json.Unmarshal([]byte(body), &content); err != nil {
		return nil, errors.New("not a Tiptap document")
	}
	return &Doc{Type: "doc", Content: content}, nil
}

// IsStructured reports whether body is already a canonical Tiptap document; a legacy body fails and is round-tripped.
func IsStructured(body string) bool {
	_, err := UnmarshalJSON(body)
	return err == nil
}

// Normalize returns the canonical JSON for a structured or legacy body, so storage always holds structured content.
func Normalize(body string) (string, error) {
	if IsStructured(body) {
		return body, nil
	}
	doc, err := MarkdownToDoc(body)
	if err != nil {
		return "", err
	}
	return MarshalJSON(doc)
}

// longestBlank is more than a blank body ever takes, so a long one is not parsed to learn that it holds something.
const longestBlank = 1024

// Blank reports a body the editor draws as its one empty line, however it is stored.
func Blank(body string) bool {
	if len(body) > longestBlank {
		return false
	}
	body, err := Normalize(body)
	if err != nil {
		return false
	}
	doc, err := UnmarshalJSON(body)
	if err != nil {
		return false
	}
	return len(doc.Content) == 0 || len(doc.Content) == 1 && doc.Content[0].Type == "paragraph" && len(doc.Content[0].Content) == 0
}

// ToMarkdown renders a stored body as markdown; a structured body converts, legacy markdown passes through unchanged.
func ToMarkdown(body string) (string, error) {
	doc, err := UnmarshalJSON(body)
	if err != nil {
		return body, nil //nolint:nilerr // what doesn't parse is legacy markdown, not a failure
	}
	return docToMarkdown(doc)
}

// SearchText returns the markdown rendering of a body for FTS indexing; legacy markdown passes through.
func SearchText(body string) string {
	md, err := ToMarkdown(body)
	if err != nil {
		return body
	}
	return md
}

const attachmentPathPrefix = "/api/attachments/"

// drawingTitle begins a drawing's title, which goes on with its scene file's address (web/src/components/doc/drawing/drawing.ts).
const drawingTitle = "drawing:"

// RewriteAttachmentRefs points every /api/attachments/<id> src/href in a structured body, and a drawing's scene file, at
// its mapped id, so a cloned body keeps referring to its own copied attachments rather than the source's; a legacy or
// unstructured body passes through unchanged.
func RewriteAttachmentRefs(body string, idMap map[string]string) (string, error) {
	if len(idMap) == 0 {
		return body, nil
	}
	doc, err := UnmarshalJSON(body)
	if err != nil {
		return body, nil //nolint:nilerr // what doesn't parse is legacy markdown, not a failure
	}
	rewriteAttachmentNodes(doc.Content, idMap)
	return MarshalJSON(doc)
}

func rewriteAttachmentNodes(nodes []Node, idMap map[string]string) {
	for i := range nodes {
		rewriteAttachmentAttrs(nodes[i].Attrs, idMap)
		for j := range nodes[i].Marks {
			rewriteAttachmentAttrs(nodes[i].Marks[j].Attrs, idMap)
		}
		rewriteAttachmentNodes(nodes[i].Content, idMap)
	}
}

func rewriteAttachmentAttrs(attrs map[string]any, idMap map[string]string) {
	for key, prefix := range map[string]string{"src": attachmentPathPrefix, "href": attachmentPathPrefix, "title": drawingTitle + attachmentPathPrefix} {
		v, _ := attrs[key].(string)
		id, ok := strings.CutPrefix(v, prefix)
		if newID, mapped := idMap[id]; ok && mapped {
			attrs[key] = prefix + newID
		}
	}
}

// Snippet is the plain text of a body's first block that has any, cut to limit runes, for a one-line list preview.
// Headings are passed over while prose follows, since a doc's first heading tends to repeat its title.
func Snippet(body string, limit int) string {
	doc, err := UnmarshalJSON(body)
	if err != nil {
		return cutRunes(strings.TrimLeft(firstLine(body), "#>-* "), limit)
	}
	if text := firstText(doc.Content, true); text != "" {
		return cutRunes(text, limit)
	}
	return cutRunes(firstText(doc.Content, false), limit)
}

func firstText(blocks []Node, skipHeadings bool) string {
	for _, n := range blocks {
		if skipHeadings && n.Type == "heading" {
			continue
		}
		if text := strings.TrimSpace(plainText(n, " · ")); text != "" {
			return text
		}
	}
	return ""
}

// plainText joins a text block's runs as written, and puts gap between a container's blocks and at a hard break, so list items stay apart.
func plainText(n Node, gap string) string {
	if n.Text != "" {
		return n.Text
	}
	if n.Type == "hardBreak" {
		return gap
	}
	if n.Type == "mention" {
		label, _ := n.Attrs["label"].(string)
		return label
	}
	sep := gap
	if n.Type == "paragraph" || n.Type == "heading" || n.Type == "codeBlock" {
		sep = ""
	}
	parts := make([]string, 0, len(n.Content))
	for _, child := range n.Content {
		if text := plainText(child, gap); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, sep)
}

func firstLine(s string) string {
	for line := range strings.Lines(s) {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func cutRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}

// PlainText is a body's text with no markup, its blocks apart by a space, for counting words; legacy markdown passes through.
func PlainText(body string) string {
	doc, err := UnmarshalJSON(body)
	if err != nil {
		return body
	}
	return plainText(Node{Content: doc.Content}, " ")
}
