package richtext

import (
	"bytes"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// newReader is goldmark held to work in step with the text. For some openings that never close it looks at the rest of the
// text again each time, so a body of 200 KB took minutes, inside the one write that saves it. Each limit is far past what
// people write, and past it such an opening is the text it is written as.
func newReader(exts ...goldmark.Extender) goldmark.Markdown {
	blocks, inlines := parser.DefaultBlockParsers(), parser.DefaultInlineParsers()
	for i, p := range blocks {
		if p.Value == parser.NewListParser() || p.Value == parser.NewBlockquoteParser() {
			blocks[i].Value = shallow{p.Value.(parser.BlockParser)} //nolint:forcetypeassert // it is one of the two above
		}
	}
	for i, p := range inlines {
		switch p.Value {
		case parser.NewCodeSpanParser():
			inlines[i].Value = closedSpans{parser.NewCodeSpanParser()}
		case parser.NewLinkParser():
			inlines[i].Value = fewLinks{parser.NewLinkParser()}
		case parser.NewEmphasisParser():
			inlines[i].Value = fewMarks{parser.NewEmphasisParser()}
		}
	}
	return goldmark.New(goldmark.WithExtensions(exts...), goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(blocks...), parser.WithInlineParsers(inlines...), parser.WithParagraphTransformers(util.Prioritized(fewDefinitions{parser.LinkReferenceParagraphTransformer}, 100)),
	)))
}

// strikethrough is extension.Strikethrough with fewMarks.
type strikethrough struct{}

func (strikethrough) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(fewMarks{extension.NewStrikethroughParser()}, 500)))
}

// shallow opens a list or a quote up to maxNesting deep, which is as deep as a body keeps them. The markers past that are
// skipped, so what they hold ends up in the last one that fits, as unnested does with a stored body.
type shallow struct{ parser.BlockParser }

func (p shallow) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	depth := 0
	for n := parent; n != nil; n = n.Parent() {
		if n.Kind() == ast.KindList || n.Kind() == ast.KindBlockquote {
			depth++
		}
	}
	at, pos := reader.Position()
	node, state := p.BlockParser.Open(parent, reader, pc)
	if node == nil || depth < maxNesting {
		return node, state
	}
	reader.SetPosition(at, pos)
	line, _ := reader.PeekLine()
	skip := 0
	for size := markerSize(line); size > 0; size = markerSize(line[skip:]) {
		skip += size
	}
	reader.Advance(skip)
	return nil, parser.NoChildren
}

// markerSize is how long the list or quote marker line begins with is, with the spaces before it, 0 for none.
func markerSize(line []byte) int {
	mark := bytes.TrimLeft(line, " \t")
	rest := bytes.TrimLeft(mark, "0123456789")
	digits, indent := len(mark)-len(rest), len(line)-len(mark)
	if len(rest) == 0 || indent > 4 || digits > 9 {
		return 0
	}
	if digits == 0 && rest[0] == '>' {
		return indent + 1
	}
	if digits > 0 && !bytes.ContainsRune([]byte(".)"), rune(rest[0])) || digits == 0 && !bytes.ContainsRune([]byte("-*+"), rune(rest[0])) {
		return 0
	}
	if len(rest) > 1 && !util.IsSpace(rest[1]) {
		return 0
	}
	return indent + digits + 1
}

// maxMarks is how many runs of "*", "_" and "~" one paragraph or cell may hold: each that closes is held against every one
// before it that is still open.
const maxMarks = 2000

var marksKey = parser.NewContextKey()

type marksIn struct {
	parent ast.Node
	n      int
}

// fewMarks reads up to maxMarks of its marks in one block.
type fewMarks struct{ parser.InlineParser }

func (p fewMarks) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	in, _ := pc.Get(marksKey).(marksIn)
	if in.parent != parent {
		in = marksIn{parent: parent}
	}
	if in.n >= maxMarks {
		return nil
	}
	node := p.InlineParser.Parse(parent, block, pc)
	if node != nil {
		in.n++
		pc.Set(marksKey, in)
	}
	return node
}

// maxDefinitions is how many lines a paragraph of link definitions may have: every line after each of them is moved up again.
const maxDefinitions = 5000

type fewDefinitions struct{ parser.ParagraphTransformer }

func (p fewDefinitions) Transform(node *ast.Paragraph, reader text.Reader, pc parser.Context) {
	if node.Lines().Len() <= maxDefinitions {
		p.ParagraphTransformer.Transform(node, reader, pc)
	}
}

var backticksKey = parser.NewContextKey()

// backticksIn is where the last run of each length of backticks in a block begins.
type backticksIn struct {
	parent ast.Node
	last   map[int]int
}

// closedSpans reads a code span only where a run of as many backticks follows to close it.
type closedSpans struct{ parser.InlineParser }

func (p closedSpans) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	in, _ := pc.Get(backticksKey).(backticksIn)
	if in.parent != parent {
		in = backticksIn{parent: parent, last: lastBackticks(block)}
		pc.Set(backticksKey, in)
	}
	line, segment := block.PeekLine()
	opener := len(line) - len(bytes.TrimLeft(line, "`"))
	if in.last[opener] > segment.Start {
		return p.InlineParser.Parse(parent, block, pc)
	}
	block.Advance(opener)
	return ast.NewTextSegment(segment.WithStop(segment.Start + opener))
}

func lastBackticks(block text.Reader) map[int]int {
	last := map[int]int{}
	at, pos := block.Position()
	defer block.SetPosition(at, pos)
	for {
		line, segment := block.PeekLine()
		if line == nil {
			return last
		}
		for i := 0; i < len(line); i++ {
			n := len(line[i:]) - len(bytes.TrimLeft(line[i:], "`"))
			if n > 0 {
				last[n] = segment.Start + i
				i += n
			}
		}
		block.AdvanceLine()
	}
}

// maxLinkWork is how much a text's links may cost: the characters read for targets that never end, and at each "]" the
// lines of its paragraph, which goldmark looks through for the one it is on.
const maxLinkWork = 16 << 20

var linkWorkKey = parser.NewContextKey()

// fewLinks reads links until they have cost maxLinkWork.
type fewLinks struct{ parser.InlineParser }

func (p fewLinks) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	work, _ := pc.Get(linkWorkKey).(int)
	if work > maxLinkWork {
		return nil
	}
	line, _ := block.PeekLine()
	if line[0] == ']' {
		work += parent.Lines().Len()
	}
	node := p.InlineParser.Parse(parent, block, pc)
	if target, ok := bytes.CutPrefix(line, []byte("](")); ok && node == nil {
		work += targetSize(target)
	}
	pc.Set(linkWorkKey, work)
	return node
}

// CloseBlock turns the brackets that opened no link back into text.
func (p fewLinks) CloseBlock(parent ast.Node, block text.Reader, pc parser.Context) {
	if inner, ok := p.InlineParser.(parser.CloseBlocker); ok {
		inner.CloseBlock(parent, block, pc)
	}
}

// targetSize is how far a link's target is read for its end.
func targetSize(target []byte) int {
	end := bytes.IndexAny(target, " \t\n")
	if bytes.HasPrefix(target, []byte("<")) {
		end = bytes.IndexByte(target, '>')
	}
	if end < 0 {
		return len(target)
	}
	return end
}
