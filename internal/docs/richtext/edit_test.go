package richtext

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// Each holds a part this version doesn't know. Its words are written, nothing else it says.
func TestToMarkdown_AnUnknownPart_IsTheWordsInIt(t *testing.T) {
	t.Parallel()
	words := `"content":[{"type":"paragraph","content":[{"type":"text","text":"the words"}]}]`
	for name, block := range map[string]string{
		"a block":                `{"type":"callout","attrs":{"by":"alice@example.com"},` + words + `}`,
		"a known item in a list": `{"type":"toggleList","content":[{"type":"taskItem","attrs":{"checked":true,"by":"alice@example.com"},` + words + `}]}`,
		"in a paragraph":         `{"type":"paragraph","content":[{"type":"chip","attrs":{"by":"alice@example.com"}},{"type":"footnote","attrs":{"by":"alice@example.com"},"content":[{"type":"text","text":"the words"}]}]}`,
		"a mark":                 `{"type":"paragraph","content":[{"type":"text","text":"the "},{"type":"text","text":"words","marks":[{"type":"comment","attrs":{"by":"alice@example.com"}}]}]}`,
	} {
		body := `{"type":"doc","content":[` + block + `]}`
		md := ToMarkdown(body)
		assert.Contains(t, md, "the words", name)
		assert.NotContains(t, md, "alice", name)
		_, err := Edited(body, []textedit.Edit{{Find: "words", Replace: "text"}})
		require.ErrorIs(t, err, errUnknownPart, name)
	}
}

func TestEdited_ATextThisVersionKnowsAllOf(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"# Plan\n\nold **words**", Normalize("- [x] old\n\n| a |\n|---|\n| `b` |\n\n> ![s](/api/attachments/a)\n\n[@alice](/people/u-1) <u>u</u> ~~s~~\n\n---")} {
		md, err := Edited(body, []textedit.Edit{{Find: "old", Replace: "new"}})
		require.NoError(t, err)
		assert.Contains(t, md, "new")
	}
}
