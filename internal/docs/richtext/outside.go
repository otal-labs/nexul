package richtext

import (
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var (
	// bareMention is an @login not inside a word, an address, a path or a link's text.
	bareMention = regexp.MustCompile(`(^|[^\w.\[/])@([\w-]+)`)
	// personLink is a person mention as ToMarkdown writes it.
	personLink = regexp.MustCompile(`\[@[^\]\n]*\]\(/people/([^)\s]+)\)`)
	// instanceLink is a link or image whose target is a path on the instance, such as /tickets/<id> or /api/attachments/<id>.
	instanceLink = regexp.MustCompile(`\]\((/[^)\s]*)\)`)
)

// Outsider is how a mentioned person shows to a reader outside Nexul: by their login there, else by name.
type Outsider struct {
	Login string
	Name  string
}

// People finds a mentioned person by user id or by Nexul login, false when nobody in Nexul is that person.
type People func(userID, login string) (Outsider, bool)

// ForOutside rewrites markdown for a reader who is not signed in at base: a link or image to an instance path points
// at base, and a person mention becomes @<their login there>, or their name when they have none, so a Nexul login,
// which can be an email, never shows and a stranger who shares it is never pinged. With bare, a chat message's plain
// @login is a mention too; an @handle nobody in Nexul holds stays as it is. Code is left alone.
func ForOutside(md, base string, people People, bare bool) string {
	base = strings.TrimRight(base, "/")
	var b strings.Builder
	at := 0
	for _, code := range codeIn(md) {
		b.WriteString(outsideText(md[at:code.Start], base, people, bare))
		b.WriteString(md[code.Start:code.Stop])
		at = code.Stop
	}
	b.WriteString(outsideText(md[at:], base, people, bare))
	return b.String()
}

// codeIn is where the lines of fenced blocks and the code spans of md are, in order, as a reader of markdown
// finds them: a line that looks like a fence may be inside a longer one.
func codeIn(md string) []text.Segment {
	var out []text.Segment
	var find func(n ast.Node)
	find = func(n ast.Node) {
		if block, ok := n.(*ast.FencedCodeBlock); ok {
			out = append(out, block.Lines().Sliced(0, block.Lines().Len())...)
			return
		}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if words, ok := c.(*ast.Text); ok && n.Kind() == ast.KindCodeSpan {
				out = append(out, words.Segment)
			}
			find(c)
		}
	}
	find(goldmark.New(goldmark.WithExtensions(Tables)).Parser().Parse(text.NewReader([]byte(md))))
	return out
}

func outsideText(md, base string, people People, bare bool) string {
	if !bare {
		return outsideLinks(md, base, people)
	}
	md = bareMention.ReplaceAllStringFunc(md, func(m string) string {
		sub := bareMention.FindStringSubmatch(m)
		who, ok := people("", sub[2])
		if !ok {
			return m
		}
		return sub[1] + shown(who, "")
	})
	return outsideLinks(md, base, people)
}

func outsideLinks(md, base string, people People) string {
	md = personLink.ReplaceAllStringFunc(md, func(m string) string {
		id := personLink.FindStringSubmatch(m)[1]
		who, _ := people(id, "")
		return shown(who, base+"/people/"+id)
	})
	return instanceLink.ReplaceAllString(md, "]("+base+"$1)")
}

// shown is who as @login there, else their name, linked to page when it is set.
func shown(who Outsider, page string) string {
	if who.Login != "" {
		return "@" + who.Login
	}
	name := escapeMarkdownText(who.Name)
	if name == "" {
		name = "a Nexul member"
	}
	if page == "" {
		return "**" + name + "**"
	}
	return "[" + name + "](" + page + ")"
}
