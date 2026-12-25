package richtext

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// maxNesting is the most blocks inside blocks a body keeps, fifty lists in one another. Each level is written again on
// every line under it, so a small body nested thousands deep became megabytes of markdown.
const maxNesting = 100

// unnested appends nodes to out, with the blocks nested past maxNesting set side by side in the last one that fits.
func unnested(out, nodes []Node, depth int, lifted bool) []Node {
	for _, n := range nodes {
		if lifted && n.Type == "paragraph" && len(n.Content) == 0 {
			continue // the first line an item needs, and nothing outside one
		}
		var holder, part bool
		switch n.Type {
		case "blockquote", "bulletList", "orderedList", "taskList", "table":
			holder = true
		case "listItem", "taskItem", "tableRow", "tableHeader", "tableCell":
			part = true
		}
		if holder && depth >= maxNesting || part && lifted {
			out = unnested(out, n.Content, depth, true)
			continue
		}
		if holder || part {
			n.Content = unnested(nil, n.Content, depth+1, false)
		}
		out = append(out, n)
	}
	return out
}

// Tables reads GFM tables like extension.Table, up to a number of cells in step with the text. The reader gives every
// row as many cells as its header has, so a wide header over many short rows made billions from a few hundred KB.
var Tables goldmark.Extender = tableReader{}

type tableReader struct{}

func (tableReader) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		parser.WithParagraphTransformers(util.Prioritized(boundedTables{extension.NewTableParagraphTransformer()}, 200)),
		parser.WithASTTransformers(util.Prioritized(extension.NewTableASTTransformer(), 0)),
	)
	m.Renderer().AddOptions(renderer.WithNodeRenderers(util.Prioritized(extension.NewTableHTMLRenderer(), 500)))
}

type boundedTables struct{ parser.ParagraphTransformer }

// spareCells is how many cells of a body may be ones its short rows leave out.
const spareCells = 10_000

var tableCells = parser.NewContextKey()

// Transform leaves a table past the bound as the text it was written as.
func (t boundedTables) Transform(p *ast.Paragraph, reader text.Reader, pc parser.Context) {
	columns := 0
	for _, line := range p.Lines().Sliced(0, p.Lines().Len()) {
		if raw := line.Value(reader.Source()); len(bytes.Trim(raw, "|:- \t\n")) == 0 {
			columns = max(columns, bytes.Count(raw, []byte("|"))+1)
		}
	}
	read, _ := pc.Get(tableCells).(int)
	read += columns * p.Lines().Len()
	if read > len(reader.Source())+spareCells {
		return
	}
	pc.Set(tableCells, read)
	t.ParagraphTransformer.Transform(p, reader, pc)
}
