package docs

import (
	"bytes"
	"cmp"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"golang.org/x/text/unicode/bidi"

	"github.com/otal-labs/nexul/internal/docs/richtext"
)

const (
	attachmentPath = "/api/attachments/"
	// htmlPageLanguage is the code block the editor runs as a sandboxed page (client-core/htmlPage.ts); a public page never runs it.
	htmlPageLanguage = "html-page"
	htmlPageNotice   = "An interactive part of this page shows only in Nexul."
	// privateLinkText stands in for a link's text when that text was the private address itself.
	privateLinkText = "(private link)"
)

// publicLinks rewrites where a published page's links point: to a doc the site lists, to a file of the page, or off
// the instance; anything else on the instance is dropped.
type publicLinks struct {
	// prefix is the site's path, "/pub/<site>/".
	prefix string
	docID  string
	listed map[string]bool
	// host is the instance's, whose other pages a stranger can't open; empty when it has no address yet.
	host string
	// noFiles drops the page's attachments, as a share link shows none.
	noFiles bool
	// files, when set, collects the id of each of the page's files a link or an image points at.
	files map[string]bool
}

// forDoc is l for one page, whose files its links point at.
func (l publicLinks) forDoc(docID string) publicLinks {
	l.docID = docID
	return l
}

// href is where raw points for a stranger, false when it must point nowhere.
func (l publicLinks) href(raw string) (string, bool) {
	to, ok := l.target(raw)
	if id, file := strings.CutPrefix(to, l.prefix+l.docID+"/files/"); file && l.files != nil {
		l.files[id] = true
	}
	return to, ok
}

func (l publicLinks) target(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "#") {
		return raw, true
	}
	u, err := url.Parse(raw)
	if err != nil || raw == "" {
		return "", false
	}
	if strings.HasPrefix(raw, l.prefix) {
		return l.onSite(u)
	}
	if !l.onInstance(u) {
		return offInstance(raw, u.Scheme)
	}
	if id, ok := strings.CutPrefix(u.Path, attachmentPath); ok && fileID.MatchString(id) && !l.noFiles {
		return l.prefix + l.docID + "/files/" + id, true
	}
	if id := linkedDocID(u.Path); l.listed[id] {
		return l.prefix + id, true
	}
	return "", false
}

// onSite keeps a path the page already points into the site only while, cleaned of dot segments, it stays there.
func (l publicLinks) onSite(u *url.URL) (string, bool) {
	clean := path.Clean(u.Path)
	if !strings.HasPrefix(clean+"/", l.prefix) || u.RawQuery != "" {
		return "", false
	}
	if clean+"/" == l.prefix {
		clean = l.prefix
	}
	if u.Fragment != "" {
		clean += "#" + url.PathEscape(u.Fragment)
	}
	return clean, true
}

// offInstance keeps an address elsewhere only for the schemes a reader follows; a script scheme points nowhere.
func offInstance(raw, scheme string) (string, bool) {
	if scheme == "http" || scheme == "https" || scheme == "mailto" {
		return raw, true
	}
	return "", false
}

// onInstance is a relative address, or one on the instance's own host.
func (l publicLinks) onInstance(u *url.URL) bool {
	if u.Scheme == "" && u.Host == "" {
		return true
	}
	return l.host != "" && strings.EqualFold(u.Hostname(), l.host)
}

// linkedDocID is the doc a path on the instance opens: the last part of a path through /docs/, empty for any other.
func linkedDocID(path string) string {
	_, rest, ok := strings.Cut(path, "/docs/")
	if !ok {
		return ""
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	return parts[len(parts)-1]
}

// markdown renders a stored body for a stranger.
func (l publicLinks) markdown(body string) (string, error) {
	body, err := richtext.Normalize(body)
	if err != nil {
		return "", err
	}
	doc, err := richtext.UnmarshalJSON(body)
	if err != nil {
		return "", err
	}
	doc.Content = l.nodes(doc.Content)
	out, err := richtext.MarshalJSON(doc)
	if err != nil {
		return "", err
	}
	return richtext.JSONToMarkdown(out)
}

func (l publicLinks) nodes(in []richtext.Node) []richtext.Node {
	out := make([]richtext.Node, 0, len(in))
	for _, n := range in {
		switch {
		case n.Type == "mention":
			if t, ok := l.mention(n); ok {
				out = append(out, t)
			}
			continue
		case n.Type == "image":
			src, _ := n.Attrs["src"].(string)
			href, ok := l.href(src)
			if !ok {
				continue
			}
			n.Attrs = map[string]any{"src": href, "alt": n.Attrs["alt"], "title": l.imageTitle(n.Attrs["title"])}
		case n.Type == "codeBlock" && n.Attrs["language"] == htmlPageLanguage:
			out = append(out, richtext.Node{Type: "paragraph", Content: []richtext.Node{{Type: "text", Text: htmlPageNotice, Marks: []richtext.Mark{{Type: "italic"}}}}})
			continue
		}
		if raw, ok := l.droppedLink(n.Marks); ok && sameAddress(n.Text, raw) {
			n.Text = privateLinkText
		}
		n.Text = l.scrubDocAddresses(n.Text)
		n.Marks = l.marks(n.Marks)
		n.Content = l.nodes(n.Content)
		out = append(out, n)
	}
	return out
}

// droppedLink is the address of a link mark that must point nowhere, false when there is none.
func (l publicLinks) droppedLink(marks []richtext.Mark) (string, bool) {
	for _, m := range marks {
		if m.Type != "link" {
			continue
		}
		raw, _ := m.Attrs["href"].(string)
		if _, ok := l.href(raw); !ok {
			return raw, true
		}
	}
	return "", false
}

// imageTitle is an image's title as the page shows it: a drawing's names its scene file, which only the editor opens.
func (l publicLinks) imageTitle(v any) string {
	title, _ := v.(string)
	if strings.HasPrefix(title, "drawing:") {
		return ""
	}
	return l.scrubDocAddresses(title)
}

// docAddress is a doc's address written in text, an instance's or any other: a path through /docs/ that ends in an id.
var docAddress = regexp.MustCompile(`\S*/docs/(?:[^\s/]+/)*([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|[0-9a-fA-F]{32})/?`)

// scrubDocAddresses replaces each address of a doc the site doesn't list, wherever it is written, so no workspace slug,
// project key or doc id of a private doc is left in a link's text, typed prose or code.
func (l publicLinks) scrubDocAddresses(text string) string {
	if !strings.Contains(text, "/docs/") {
		return text
	}
	return docAddress.ReplaceAllStringFunc(text, func(addr string) string {
		if l.listed[docAddress.FindStringSubmatch(addr)[1]] {
			return addr
		}
		return privateLinkText
	})
}

// sameAddress reports link text that is its own address, a pasted link, give or take its scheme and a trailing slash.
func sameAddress(text, raw string) bool {
	bare := func(s string) string {
		s = strings.TrimRight(strings.TrimSpace(s), "/")
		if _, rest, ok := strings.Cut(s, "://"); ok {
			return rest
		}
		return s
	}
	return text != "" && bare(text) == bare(raw)
}

// marks drops a link mark that must point nowhere, leaving its text.
func (l publicLinks) marks(in []richtext.Mark) []richtext.Mark {
	out := make([]richtext.Mark, 0, len(in))
	for _, m := range in {
		if m.Type == "link" {
			raw, _ := m.Attrs["href"].(string)
			href, ok := l.href(raw)
			if !ok {
				continue
			}
			m.Attrs = map[string]any{"href": href}
		}
		out = append(out, m)
	}
	return out
}

// mention is a listed doc's as a link, and nothing for any other: a doc's or ticket's label names something the site
// doesn't show, and a person's is a member's login.
func (l publicLinks) mention(n richtext.Node) (richtext.Node, bool) {
	kind, _ := n.Attrs["type"].(string)
	id, _ := n.Attrs["id"].(string)
	label, _ := n.Attrs["label"].(string)
	if kind == richtext.MentionTypeDoc && l.listed[id] {
		return richtext.Node{Type: "text", Text: label, Marks: []richtext.Mark{{Type: "link", Attrs: map[string]any{"href": l.prefix + id}}}}, true
	}
	return richtext.Node{}, false
}

// Heading is an entry of a page's table of contents.
type Heading struct {
	ID    string
	Text  string
	Level int
}

// html renders a page's markdown as HTML, raw HTML and dangerous URLs left out, every link held to the same rule again
// (an address typed as text is the one way markdown makes a link the body didn't have), and its h2 and h3 headings as a
// table of contents.
func (l publicLinks) html(md string) (string, []Heading, error) {
	src := []byte(md)
	gm := goldmark.New(
		goldmark.WithExtensions(richtext.Tables, extension.Strikethrough, extension.TaskList),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	)
	root := gm.Parser().Parse(text.NewReader(src))
	if err := showTags(root, src); err != nil {
		return "", nil, fmt.Errorf("read page: %w", err)
	}
	var toc []Heading
	var drop []ast.Node
	err := ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.Heading:
			id, _ := v.AttributeString("id")
			idBytes, _ := id.([]byte)
			if v.Level == 2 || v.Level == 3 {
				toc = append(toc, Heading{ID: string(idBytes), Text: inlineText(v, src), Level: v.Level})
			}
		case *ast.Link:
			if href, ok := l.href(string(v.Destination)); ok {
				v.Destination = []byte(href)
				return ast.WalkContinue, nil
			}
			drop = append(drop, v)
		case *ast.AutoLink:
			if _, ok := l.href(string(v.URL(src))); !ok {
				drop = append(drop, v)
			}
		case *ast.Image:
			if href, ok := l.href(string(v.Destination)); ok {
				v.Destination = []byte(href)
				return ast.WalkContinue, nil
			}
			drop = append(drop, v)
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return "", nil, fmt.Errorf("walk page: %w", err)
	}
	for _, n := range drop {
		unlink(n)
	}
	turnBlocks(root, src, "ltr")
	var b bytes.Buffer
	if err := gm.Renderer().Render(&b, src, root); err != nil {
		return "", nil, fmt.Errorf("render page: %w", err)
	}
	return b.String(), toc, nil
}

// turnBlocks marks each block whose first letter is written from the other side than the block around it, as the editor
// does (web/src/components/doc/blockDirection.ts): a left-to-right page keeps the markup it had.
func turnBlocks(n ast.Node, src []byte, around string) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		dir := around
		switch c.(type) {
		case *ast.Paragraph, *ast.Heading, *ast.List, *ast.ListItem, *ast.Blockquote, *east.Table, *east.TableCell:
			dir = cmp.Or(firstDirection(c, src), around)
		}
		if dir != around {
			c.SetAttributeString("dir", []byte(dir))
		}
		if c.Type() == ast.TypeBlock {
			turnBlocks(c, src, dir)
		}
	}
}

// firstDirection is the direction of the first letter in n, "" when it has none, such as a number.
func firstDirection(n ast.Node, src []byte) string {
	dir := ""
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) { //nolint:errcheck // the walker never returns an error
		if t, ok := c.(*ast.Text); ok && entering {
			dir = textDirection(t.Segment.Value(src))
		}
		if dir != "" {
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	return dir
}

func textDirection(s []byte) string {
	for _, r := range string(s) {
		if !unicode.IsLetter(r) {
			continue
		}
		props, _ := bidi.LookupRune(r)
		if c := props.Class(); c == bidi.R || c == bidi.AL {
			return "rtl"
		}
		return "ltr"
	}
	return ""
}

// ownTags are the tags a body's markdown is written with, for a break in a table cell or a heading and for an underline.
var ownTags = map[string]bool{"<br>": true, "<u>": true, "</u>": true}

// showTags keeps those three, and turns any other tag back into the text it was in the body: the renderer leaves raw HTML
// out, words that only look like it included, such as the <T> of a generic type.
func showTags(root ast.Node, src []byte) error {
	var tags []*ast.RawHTML
	err := ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if v, ok := n.(*ast.RawHTML); ok && entering {
			tags = append(tags, v)
		}
		return ast.WalkContinue, nil
	})
	for _, v := range tags {
		tag := v.Segments.Value(src)
		if bytes.HasPrefix(tag, []byte("<!--")) {
			v.Parent().RemoveChild(v.Parent(), v) // a note to whoever edits the page
			continue
		}
		shown := ast.NewString(tag)
		// A code string is written as it is, a raw one with its angle brackets escaped.
		shown.SetCode(ownTags[string(tag)])
		shown.SetRaw(true)
		v.Parent().ReplaceChild(v.Parent(), v, shown)
	}
	return err
}

// unlink puts a link's text where the link was: its children, or for an autolink, whose text is its address, a stand-in.
func unlink(n ast.Node) {
	parent := n.Parent()
	if parent == nil {
		return
	}
	if _, ok := n.(*ast.AutoLink); ok {
		parent.ReplaceChild(parent, n, ast.NewString([]byte(privateLinkText)))
		return
	}
	for c := n.FirstChild(); c != nil; {
		next := c.NextSibling()
		parent.InsertBefore(parent, n, c)
		c = next
	}
	parent.RemoveChild(parent, n)
}

func inlineText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) { //nolint:errcheck // the walker never returns an error
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := c.(type) {
		case *ast.Text:
			b.Write(v.Segment.Value(src))
		case *ast.String:
			if v.IsCode() {
				b.WriteByte(' ')
				return ast.WalkContinue, nil
			}
			b.Write(v.Value)
		}
		return ast.WalkContinue, nil
	})
	return strings.Join(strings.Fields(b.String()), " ")
}
