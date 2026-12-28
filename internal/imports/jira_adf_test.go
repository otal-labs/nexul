package imports

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestADFMarkdown(t *testing.T) {
	tests := []struct {
		name, doc, want string
	}{
		{"none", `null`, ""},
		{"not a document", `"plain"`, ""},
		{"heading and marked text", `{"type":"doc","content":[
			{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Plan"}]},
			{"type":"paragraph","content":[{"type":"text","text":"bold","marks":[{"type":"strong"}]},{"type":"text","text":" and "},
				{"type":"text","text":"a` + "`" + `b","marks":[{"type":"code"}]},{"type":"hardBreak"},{"type":"text","text":"gone","marks":[{"type":"strike"}]}]}]}`,
			"## Plan\n\n**bold** and ``a`b``  \n~~gone~~"},
		{"italics inside a word, and code that ends in a backtick", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"un"},{"type":"text","text":"believ","marks":[{"type":"em"}]},{"type":"text","text":"able "},
			{"type":"text","text":"` + "`a`" + `","marks":[{"type":"code"}]}]}]}`,
			"un*believ*able `` `a` ``"},
		{"italics beside bold text", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"a.","marks":[{"type":"strong"}]},{"type":"text","text":"b","marks":[{"type":"em"}]},{"type":"text","text":" c"}]}]}`,
			"**a.**_b_ c"},
		{"a web link kept, a script link left as text", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"docs","marks":[{"type":"link","attrs":{"href":"https://example.com/a (b)"}}]},{"type":"text","text":" "},
			{"type":"text","text":"click","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]}]}`,
			"[docs](https://example.com/a%20%28b%29) click"},
		{"a mention is a name that notifies nobody", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"ask "},{"type":"mention","attrs":{"id":"5b10","text":"@Alice Doe"}},{"type":"emoji","attrs":{"shortName":":smile:","text":"😄"}}]}]}`,
			"ask Alice Doe😄"},
		{"nested lists", `{"type":"doc","content":[{"type":"orderedList","attrs":{"order":3},"content":[
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]},
				{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"inner"}]}]}]}]},
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"two"}]}]}]}]}`,
			"3. one\n   - inner\n4. two"},
		{"a checklist keeps its ticks and what is nested in it", `{"type":"doc","content":[{"type":"taskList","attrs":{"localId":"l"},"content":[
			{"type":"taskItem","attrs":{"localId":"1","state":"DONE"},"content":[{"type":"text","text":"back up"},{"type":"hardBreak"},{"type":"text","text":"- twice"}]},
			{"type":"taskItem","attrs":{"localId":"2","state":"TODO"},"content":[{"type":"text","text":"migrate","marks":[{"type":"strong"}]}]},
			{"type":"taskList","attrs":{"localId":"n"},"content":[
				{"type":"taskItem","attrs":{"localId":"3","state":"DONE"},"content":[{"type":"text","text":"EU"}]},
				{"type":"blockTaskItem","attrs":{"localId":"4","state":"TODO"},"content":[{"type":"paragraph","content":[{"type":"text","text":"US"}]}]}]},
			{"type":"taskItem","attrs":{"localId":"5","state":"TODO"}}]}]}`,
			"- [x] back up  \n  \\- twice\n- [ ] **migrate**\n  - [x] EU\n  - [ ] US\n- [ ]"},
		{"code, quote and rule", `{"type":"doc","content":[
			{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1\n` + "```" + `"}]},
			{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]},{"type":"paragraph","content":[{"type":"text","text":"b"}]}]},
			{"type":"rule"}]}`,
			"````go\nx := 1\n```\n````\n\n> a\n> \n> b\n\n---"},
		{"text that reads like markup stays text", `{"type":"doc","content":[
			{"type":"paragraph","content":[{"type":"text","text":"use <div> in __init__ of *args, see https://example.com/a_b"}]},
			{"type":"paragraph","content":[{"type":"text","text":"steps"},{"type":"hardBreak"},{"type":"text","text":"- one"},{"type":"hardBreak"},{"type":"text","text":"# two"},{"type":"hardBreak"},{"type":"text","text":"> three"},{"type":"hardBreak"},{"type":"text","text":"<hr>"}]},
			{"type":"paragraph","content":[{"type":"text","text":"Note: ","marks":[{"type":"strong"}]},{"type":"text","text":"a_b","marks":[{"type":"code"}]}]}]}`,
			"use <div> in \\_\\_init\\_\\_ of \\*args, see <https://example.com/a_b>\n\nsteps  \n\\- one  \n\\# two  \n\\> three  \n\\<hr>\n\n**Note:** `a_b`"},
		{"bold text with a link in it is bold once", `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"Note:","marks":[{"type":"strong"}]},{"type":"text","text":"the plan","marks":[{"type":"strong"},{"type":"link","attrs":{"href":"https://example.com"}}]},{"type":"text","text":" v2"}]}]}`,
			"**Note:[the plan](https://example.com)** v2"},
		{"unknown nodes keep their text and drop media", `{"type":"doc","content":[
			{"type":"panel","attrs":{"panelType":"info"},"content":[{"type":"paragraph","content":[{"type":"text","text":"note"},{"type":"status","attrs":{"text":"DONE"}}]}]},
			{"type":"mediaSingle","content":[{"type":"media","attrs":{"id":"m1","type":"file"}}]},
			{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"cell"}]}]}]}]},
			{"type":"blockCard","attrs":{"url":"https://example.com/card"}}]}`,
			"noteDONE\n\ncell\n\nhttps://example.com/card"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, adfMarkdown([]byte(tt.doc)))
		})
	}
}

// TestADFMarkdown_GrowsWithTheDocumentNotFaster: a Jira document is anyone's JSON. A fence around a fence doubled per
// repeated code mark, so 40 marks asked for a terabyte; a quote per level prefixed every line below it.
func TestADFMarkdown_GrowsWithTheDocumentNotFaster(t *testing.T) {
	marks := strings.Repeat(`{"type":"code"},{"type":"strong"},`, 40)
	repeated := `{"content":[{"type":"paragraph","content":[{"type":"text","text":"x","marks":[` + strings.TrimSuffix(marks, ",") + `]}]}]}`
	lines := strings.Repeat(`{"type":"text","text":"line"},{"type":"hardBreak"},`, 500)
	deep := `{"content":[` + strings.Repeat(`{"type":"blockquote","content":[`, 500) + `{"type":"paragraph","content":[` + strings.TrimSuffix(lines, ",") + `]}` + strings.Repeat(`]}`, 500) + `]}`
	for name, doc := range map[string]string{"repeated marks": repeated, "deep quotes": deep} {
		t.Run(name, func(t *testing.T) {
			assert.Less(t, len(adfMarkdown([]byte(doc))), 4*len(doc))
		})
	}
	assert.Equal(t, "**`x`**", adfMarkdown([]byte(`{"content":[{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"code"},{"type":"code"},{"type":"strong"}]}]}]}`)))
}
