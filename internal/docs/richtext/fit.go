package richtext

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/limits"
)

const (
	// spareBytes is left under the limit for what is added to the body later: a line on who held the ticket, and its type's
	// definition of done.
	spareBytes = 50_000
	// markdownGrowth and docGrowth are more than a byte of markdown, and of a stored document, ever becomes in the editor's
	// form, so a short body is not read to be measured. A table is the exception: a short row still gets every cell.
	markdownGrowth, docGrowth = 200, 5
)

// editorAttrs is what the web editor writes on a node or a mark that the markdown it came from does not say, as JSON.
// client-core/testdata/mirrored.json holds it to the editor.
var editorAttrs = map[string]map[string]string{
	"link":        {"target": `"_blank"`, "rel": `"noopener noreferrer nofollow"`, "class": "null", "title": "null"},
	"image":       {"title": "null", "width": "null", "height": "null"},
	"orderedList": {"start": "1", "type": "null"},
	"tableRow":    {"rowheight": "null"},
	"tableHeader": {"colspan": "1", "rowspan": "1", "colwidth": "null", "align": "null"},
	"tableCell":   {"colspan": "1", "rowspan": "1", "colwidth": "null", "align": "null"},
}

// Size is how many bytes body takes as the web editor saves it, whichever form it is stored in now: a body is held to its
// limit in this one form, so what was accepted from an import or a tool can still be edited (ADR 0604).
func Size(body string) int {
	size := len(body)
	doc, err := UnmarshalJSON(body)
	if err != nil {
		if doc, err = MarkdownToDoc(body); err != nil {
			return size
		}
		size = 0
	}
	// Go writes < and & in six bytes, the browser in one.
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return len(body)
	}
	if size == 0 || plain.Len()-1 < size {
		size = plain.Len() - 1
	}
	if n := len(doc.Content); n > 0 && doc.Content[n-1].Type != "paragraph" {
		size += len(`,{"type":"paragraph"}`)
	}
	return size + unsaidBytes(upgradeChecklists(doc.Content))
}

// unsaidBytes is what the editor's own attributes add to nodes.
func unsaidBytes(nodes []Node) int {
	size := 0
	for _, n := range nodes {
		size += unsaidAttrs(n.Type, n.Attrs) + unsaidBytes(n.Content)
		for _, m := range n.Marks {
			size += unsaidAttrs(m.Type, m.Attrs)
		}
	}
	return size
}

func unsaidAttrs(typ string, attrs map[string]any) int {
	size := 0
	for key, value := range editorAttrs[typ] {
		if _, said := attrs[key]; !said {
			size += len(`"":,`) + len(key) + len(value)
		}
	}
	if size > 0 && len(attrs) == 0 {
		size += len(`,"attrs":{}`) - 1
	}
	return size
}

// short reports a body that no form of it brings near the limit.
func short(body string) bool {
	growth := markdownGrowth
	if strings.HasPrefix(body, `{"type":"doc"`) {
		growth = docGrowth
	}
	return len(body)*growth <= limits.TextBytes && (growth == docGrowth || !strings.Contains(body, "|"))
}

// Fits holds a body to the length limit in the editor's form, as limits.Text does a plain one; was is the body it replaces.
func Fits(what, body, was string) error {
	if short(body) || body == was {
		return nil
	}
	size := Size(body)
	if size <= limits.TextBytes {
		return nil
	}
	return limits.TextSize(what, size, Size(was))
}

// Fit is a markdown body from outside shortened, its end marked, until the editor can save it. It reports whether it cut.
func Fit(body string) (string, bool) {
	if short(body) {
		return body, false
	}
	fitted := limits.CutText(body)
	for {
		size := Size(fitted)
		if size <= limits.TextBytes-spareBytes {
			return fitted, fitted != body
		}
		fitted = limits.CutTextTo(body, len(fitted)*19/20*(limits.TextBytes-spareBytes)/size)
	}
}
