package richtext

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// strangeBody holds nodes this version doesn't know wherever one can stand, each saying something private.
const strangeBody = `{"type":"doc","content":[
{"type":"callout","attrs":{"by":"alice@example.com","file":"/api/attachments/secret"},"content":[{"type":"paragraph","content":[{"type":"text","text":"inside "},{"type":"chip","attrs":{"id":"secret"},"text":"secret"},{"type":"text","text":"words"}]}]},
{"type":"embed","attrs":{"label":"secret plan"}},
{"type":"paragraph","content":[{"type":"text","text":"before "},{"type":"chip","attrs":{"id":"secret"}},{"type":"text","text":"after"}]},
{"type":"taskItem","attrs":{"checked":true,"by":"secret"},"content":[{"type":"paragraph","content":[{"type":"text","text":"loose item"}]}]},
{"type":"codeBlock","content":[{"type":"text","text":"make "},{"type":"chip","attrs":{"id":"secret"}},{"type":"text","text":"test"}]},
{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"embed","attrs":{"label":"a | secret"}},{"type":"paragraph","content":[{"type":"text","text":"cell"}]}]}]}]},
{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"done"}]}]}]}]}`

// Whoever reads the text from outside gets only what is in such a node, also after an edit has left it in the text as code.
func TestToOutsideMarkdown_OfWhatItCannotShow_WritesOnlyWhatIsInIt(t *testing.T) {
	t.Parallel()
	edited := Normalize(ToMarkdown(strangeBody))
	require.Contains(t, edited, "secret plan", "an agent's edit keeps it in the document")
	for name, body := range map[string]string{"as stored": strangeBody, "after an agent's edit": edited, "after a second one": Normalize(ToMarkdown(edited)), "as markdown": ToMarkdown(strangeBody)} {
		md := ToOutsideMarkdown(body)
		assert.NotContains(t, md, "secret", name)
		assert.NotContains(t, md, "alice", name)
		assert.NotContains(t, md, "unread", name)
		for _, kept := range []string{"inside words", "before", "after", "loose item", "make test", "cell", "- [x] done"} {
			assert.Contains(t, md, kept, name)
		}
	}
}

// As the web editor saves a block, and what is left of one after somebody typed in its middle.
func TestToOutsideMarkdown_CodeThatStandsInForABlock(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ code, want string }{
		"a block":                     {`{"unread":true,"type":"callout","attrs":{"by":"secret"},"content":[{"type":"paragraph","content":[{"type":"text","text":"kept"}]}]}`, "kept"},
		"a block misplaced":           {`{"unread":true,"type":"paragraph","content":[{"type":"paragraph","content":[{"type":"text","text":"kept"}]}]}`, "kept"},
		"one an edit broke":           {`{"unread":true,"type":"embed","attrs":{"by":"secret`, "```json\n\n```"},
		"one with words around it":    {`see {"unread":true,"type":"embed","attrs":{"by":"secret"}} here`, "```json\nsee  here\n```"},
		"somebody's own example":      {`{"type":"embed","attrs":{"src":"https://example.com"}}`, "```json\n{\"type\":\"embed\",\"attrs\":{\"src\":\"https://example.com\"}}\n```"},
		"an example with that key in": {`{"type":"message","unread":true}`, "```json\n{\"type\":\"message\",\"unread\":true}\n```"},
	} {
		code, err := json.Marshal(tc.code)
		require.NoError(t, err)
		body := fmt.Sprintf(`{"type":"doc","content":[{"type":"codeBlock","attrs":{"language":"json"},"content":[{"type":"text","text":%s}]}]}`, code)
		assert.Equal(t, tc.want, ToOutsideMarkdown(body), name)
	}
}

// A body this version shows all of reads the same to everybody.
func TestToOutsideMarkdown_OfAnOrdinaryBody_IsToMarkdown(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		Normalize("# Plan\n\n- [x] one\n- two\n\n1. a\n   > b\n\n| a | b |\n| :-- | --- |\n| `x|y` | ![s](/api/attachments/a \"t\") |\n\n```go\nx := 1\n```\n\n[@alice](/people/u-1) **said** ~~no~~\n\n---"),
		"plain *markdown*", "",
	} {
		assert.Equal(t, ToMarkdown(body), ToOutsideMarkdown(body))
	}
}
