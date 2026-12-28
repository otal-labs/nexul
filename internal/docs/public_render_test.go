package docs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs/richtext"
)

const (
	listedDoc   = "0199c0de-0000-7000-8000-000000000001"
	privateDoc  = "0199c0de-0000-7000-8000-000000000002"
	pageFile    = "0199c0de-0000-7000-8000-0000000000f1"
	sceneFile   = "0199c0de-0000-7000-8000-0000000000f2"
	sitePrefix  = "/pub/AAAAAAAAAAAAAAAAAAAAAA/"
	instanceURL = "https://nexul.example.com"
)

func testLinks() publicLinks {
	return publicLinks{prefix: sitePrefix, docID: listedDoc, listed: map[string]bool{listedDoc: true}, host: "nexul.example.com"}
}

// Each way a published page could point a stranger at something outside the site: only a listed doc, the page's own
// files and addresses off the instance survive; everything else on the instance, and every script scheme, is dropped.
func TestPublicLinks_PointOnlyAtTheSiteOrOffTheInstance(t *testing.T) {
	cases := []struct {
		name, raw, want string
		ok              bool
	}{
		{"a private doc by its web address", instanceURL + "/acme/docs/WEB/" + privateDoc, "", false},
		{"a private doc by its mention path", "/docs/" + privateDoc, "", false},
		{"a ticket on the instance", instanceURL + "/acme/tickets/WEB-12", "", false},
		{"a relative path", "settings/people", "", false},
		{"a script", "javascript:alert(1)", "", false},
		{"another host with no scheme", "//evil.example.org/x", "", false},
		{"out of the site by dot segments", sitePrefix + "../../settings", "", false},
		{"a site path that stays in it", sitePrefix + "x/../" + listedDoc, sitePrefix + listedDoc, true},
		{"a listed doc by its web address", instanceURL + "/acme/docs/WEB/" + listedDoc, sitePrefix + listedDoc, true},
		{"a listed doc by its mention path", "/docs/" + listedDoc, sitePrefix + listedDoc, true},
		{"a file of the instance", "/api/attachments/" + pageFile, sitePrefix + listedDoc + "/files/" + pageFile, true},
		{"an anchor on the page", "#setup", "#setup", true},
		{"an address off the instance", "https://example.org/guide", "https://example.org/guide", true},
		{"mail", "mailto:help@example.org", "mailto:help@example.org", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := testLinks().href(c.raw)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

// A body with each thing a stranger must not get: its markdown and HTML keep the prose, drop the link, the private
// doc's title and every person's login, and never run the html-page block.
func TestPublicPage_KeepsTheProseAndDropsWhatIsPrivate(t *testing.T) {
	body := `{"type":"doc","content":[
{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Setup"}]},
{"type":"paragraph","content":[
 {"type":"text","text":"See the plan","marks":[{"type":"link","attrs":{"href":"` + instanceURL + `/acme/docs/WEB/` + privateDoc + `"}}]},
 {"type":"text","text":" and "},
 {"type":"mention","attrs":{"type":"doc","id":"` + privateDoc + `","label":"Secret roadmap"}},
 {"type":"mention","attrs":{"type":"doc","id":"` + listedDoc + `","label":"Install guide"}},
 {"type":"text","text":", ask "},
 {"type":"mention","attrs":{"type":"person","id":"u-1","label":"alice"}},
 {"type":"mention","attrs":{"type":"person","id":"u-2","label":"bob@example.org"}},
 {"type":"text","text":" or read "},
 {"type":"text","text":"` + instanceURL + `/acme/docs/WEB/` + privateDoc + `","marks":[{"type":"link","attrs":{"href":"` + instanceURL + `/acme/docs/WEB/` + privateDoc + `"}}]},
 {"type":"text","text":" or see https://other.example.net/acme/docs/WEB/` + privateDoc + ` now","marks":[{"type":"link","attrs":{"href":"/docs/` + privateDoc + `"}}]},
 {"type":"text","text":" or typed /acme/docs/WEB/` + privateDoc + `, then"},
 {"type":"text","text":" <script>alert(1)</script> <!-- internal: ask Bob -->"}]},
{"type":"codeBlock","attrs":{"language":"html-page"},"content":[{"type":"text","text":"<script>alert(1)</script>"}]},
{"type":"paragraph","content":[{"type":"image","attrs":{"src":"/api/attachments/` + pageFile + `","alt":"Drawing","title":"drawing:/api/attachments/` + sceneFile + `"}}]},
{"type":"paragraph","content":[{"type":"image","attrs":{"src":"/api/attachments/` + pageFile + `","alt":"Chart","title":"from /acme/docs/WEB/` + privateDoc + `"}}]},
{"type":"embed","attrs":{"src":"` + instanceURL + `/acme/docs/WEB/` + privateDoc + `","label":"Salaries 2027"}},
{"type":"callout","attrs":{"by":"bob@example.org","file":"/api/attachments/` + sceneFile + `"},"content":[{"type":"paragraph","content":[
 {"type":"mention","attrs":{"type":"person","id":"u-1","label":"alice"}},{"type":"text","text":"Mind the gap"}]}]}]}`

	md, err := testLinks().markdown(body)
	require.NoError(t, err)
	assert.Contains(t, md, "Mind the gap")
	assert.NotContains(t, md, "Salaries", "what a block this version can't show says of itself is for the editor")
	edited, err := testLinks().markdown(richtext.Normalize(richtext.ToMarkdown(body)))
	require.NoError(t, err)
	assert.Contains(t, edited, "Mind the gap")
	for _, private := range []string{"Salaries", "alice", "bob@example.org", sceneFile, "unread"} {
		assert.NotContains(t, edited, private, "nor once an agent's edit made it code")
	}
	assert.Contains(t, md, "See the plan")
	assert.NotContains(t, md, "Secret roadmap")
	assert.NotContains(t, md, "]("+instanceURL)
	assert.Contains(t, md, "[Install guide]("+sitePrefix+listedDoc+")")
	assert.NotContains(t, md, "alice", "a member's login stays off the internet")
	assert.NotContains(t, md, "bob@example.org")
	assert.Contains(t, md, htmlPageNotice)
	assert.NotContains(t, md, privateDoc, "a private doc's address, as a link's text, inside it, or typed, names its workspace, project key and id")
	assert.Contains(t, md, privateLinkText)
	assert.NotContains(t, md, sceneFile, "a drawing's scene is the editor's, so its private path stays off the page")
	assert.Contains(t, md, sitePrefix+listedDoc+"/files/"+pageFile, "the drawing itself still shows")

	html, toc, err := testLinks().html(md)
	require.NoError(t, err)
	assert.NotContains(t, html, "<script>")
	assert.NotContains(t, html, "ask Bob", "a comment is for whoever edits the page")
	assert.NotContains(t, html, `href="`+instanceURL, "an address typed as text never becomes a link")
	assert.Contains(t, html, `href="`+sitePrefix+listedDoc+`"`)
	assert.Equal(t, []Heading{{ID: "setup", Text: "Setup", Level: 2}}, toc)
}

// The renderer drops raw HTML, and once dropped with it the break between two lines of a table cell, joining their words,
// and any word written in angle brackets.
func TestPublicPage_KeepsCellBreaksUnderlinesAndWordsInAngleBrackets(t *testing.T) {
	body := `{"type":"doc","content":[
{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader","content":[
 {"type":"paragraph","content":[{"type":"text","text":"first"}]},{"type":"paragraph","content":[{"type":"text","text":"second"}]}]}]}]},
{"type":"paragraph","content":[{"type":"text","text":"A List<T> of <script>alert(1)</script> is "},{"type":"text","text":"typed","marks":[{"type":"underline"}]}]}]}`
	md, err := testLinks().markdown(body)
	require.NoError(t, err)
	page, _, err := testLinks().html(md)
	require.NoError(t, err)
	assert.Contains(t, page, "first<br>second")
	assert.Contains(t, page, "A List&lt;T&gt; of &lt;script&gt;alert(1)&lt;/script&gt; is <u>typed</u>")
	assert.NotContains(t, page, "omitted")
}

// Each block of a page is laid out from the side its own first letter is written from, and a left-to-right page's markup
// is the one it always had.
func TestPublicPage_TurnsABlockByItsOwnFirstLetter(t *testing.T) {
	cases := []struct{ name, md, want string }{
		{"left to right", "# Plan\n\n- one\n- مرحبا two", "<h1 id=\"plan\">Plan</h1>\n<ul>\n<li>one</li>\n<li dir=\"rtl\">مرحبا two</li>\n</ul>\n"},
		{"a paragraph", "`npm`: 12\n\n(مرحبا) hello\n\n12", "<p><code>npm</code>: 12</p>\n<p dir=\"rtl\">(مرحبا) hello</p>\n<p>12</p>\n"},
		{"a list, whose numbers follow it", "- שלום\n- 100\n- hello", "<ul dir=\"rtl\">\n<li>שלום</li>\n<li>100</li>\n<li dir=\"ltr\">hello</li>\n</ul>\n"},
		{"a quote", "> سلام\n>\n> hi", "<blockquote dir=\"rtl\"><p>سلام</p>\n<p dir=\"ltr\">hi</p>\n</blockquote>\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := testLinks().html(c.md)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
	table, _, err := testLinks().html("| اسم | عدد |\n| --- | --- |\n| Acme | 4 |")
	require.NoError(t, err)
	assert.Contains(t, table, `<table dir="rtl">`)
	assert.Contains(t, table, `<td dir="ltr">Acme</td>`)
	assert.Contains(t, table, "<td>4</td>", "a number keeps its column's side")
}
