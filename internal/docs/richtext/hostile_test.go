package richtext

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A body is rendered inside the write that saves it, so one that took the square of its length held up every other write.
func TestMarkdown_ManyTagsOrMentions_TakeTimeInStepWithTheirNumber(t *testing.T) {
	t.Parallel()
	start := time.Now()
	body, err := json.Marshal(Node{Type: "doc", Content: []Node{{Type: "paragraph", Content: []Node{{Type: "text", Text: strings.Repeat("<a ", 100_000)}}}}})
	require.NoError(t, err)
	_, err = ToMarkdown(string(body))
	require.NoError(t, err)
	_, err = Normalize(strings.Repeat("<u>x ", 20_000))
	require.NoError(t, err)
	var people strings.Builder
	for i := range 250_000 {
		fmt.Fprintf(&people, "[@a](/people/%d) ", i)
	}
	assert.Len(t, AddedPersonMentions("", people.String()), 250_000)
	// With -race it takes 6 seconds, 26 on a busy GitHub runner; in the square of the length it took over 150.
	assert.Less(t, time.Since(start), time.Minute, "it takes a fraction of a second, and took minutes")
}

// Each of these is a few KB that became megabytes, gigabytes from a body twenty times as long, made inside the write
// that saves it.
func TestConvert_ASmallBody_BecomesNoLargeOne(t *testing.T) {
	t.Parallel()
	nested := func(open, inner, shut string) string {
		return `{"type":"doc","content":[` + strings.Repeat(open, 2000) + inner + strings.Repeat(shut, 2000) + `]}`
	}
	paragraph := `{"type":"paragraph","content":[{"type":"text","text":"a"}]}`
	paragraphs := strings.Repeat(paragraph+",", 1999) + paragraph
	bodies := map[string]string{
		"a wide header over many short rows": strings.Repeat("a|", 1000) + "\n" + strings.Repeat("-|", 1000) + "\n" + strings.Repeat("|\n", 1000),
		"many tables of that kind":           strings.Repeat(strings.Repeat("a|", 90)+"\n"+strings.Repeat("-|", 90)+"\n"+strings.Repeat("|\n", 90)+"\n", 20),
		"emphasis in emphasis":               strings.Repeat("*", 1000) + strings.Repeat("a*", 1000),
		"one wide row and many empty ones": `{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[` +
			strings.Repeat(`{"type":"tableCell"},`, 1999) + `{"type":"tableCell"}]}` + strings.Repeat(`,{"type":"tableRow"}`, 2000) + `]}]}`,
		"quotes in quotes":         nested(`{"type":"blockquote","content":[`, paragraphs, `]}`),
		"quotes and lists in turn": strings.Repeat("> - ", 12_500),
		"lists in lists":           nested(`{"type":"bulletList","content":[{"type":"listItem","content":[`, paragraphs, `]}]}`),
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			stored, err := Normalize(body)
			require.NoError(t, err)
			assert.Less(t, len(stored), 1_500_000, "the stored body")
			md, err := ToMarkdown(stored)
			require.NoError(t, err)
			assert.Less(t, len(md), 1_500_000, "its markdown")
		})
	}
}

func TestNormalize_ListsAndQuotesNestedThousandsDeep_KeepTheirTextAndReadBack(t *testing.T) {
	t.Parallel()
	stored, err := Normalize(strings.Repeat("> ", 6000) + "**kept**\n\n" + strings.Repeat("- ", 6000) + "too")
	require.NoError(t, err)
	doc, err := UnmarshalJSON(stored)
	require.NoError(t, err, "a body nested deeper than JSON is read showed as its own source")
	assert.Equal(t, "kept too", strings.Join(strings.Fields(PlainText(stored)), " "))
	quote := doc.Content[0]
	for quote.Type == "blockquote" {
		quote = quote.Content[0]
	}
	assert.Equal(t, Node{Type: "paragraph", Content: []Node{{Type: "text", Text: "kept", Marks: []Mark{{Type: "bold"}}}}}, quote)
}

func TestMarkdownToDoc_ATableWithShortRows_IsStillATable(t *testing.T) {
	t.Parallel()
	doc, err := MarkdownToDoc("a | b | c\n--- | --- | ---\n" + strings.Repeat("x\n", 2000))
	require.NoError(t, err)
	require.Equal(t, "table", doc.Content[0].Type)
	assert.Len(t, doc.Content[0].Content, 2001)
}
