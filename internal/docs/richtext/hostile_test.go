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
	_ = ToMarkdown(string(body))
	_ = Normalize(strings.Repeat("<u>x ", 20_000))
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
			stored := Normalize(body)
			assert.Less(t, len(stored), 1_500_000, "the stored body")
			md := ToMarkdown(stored)
			assert.Less(t, len(md), 1_500_000, "its markdown")
		})
	}
}

func TestNormalize_ListsAndQuotesNestedThousandsDeep_KeepTheirTextAndReadBack(t *testing.T) {
	t.Parallel()
	stored := Normalize(strings.Repeat("> ", 6000) + "**kept**\n\n" + strings.Repeat("- ", 6000) + "too")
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
	doc := MarkdownToDoc("a | b | c\n--- | --- | ---\n" + strings.Repeat("x\n", 2000))
	require.Equal(t, "table", doc.Content[0].Type)
	assert.Len(t, doc.Content[0].Content, 2001)
}

// Openings that never close: for each one the reader looked at the rest of the text again, minutes of it at this size. One at
// a time, since the clock is the judge and a busy machine would fail them together.
func TestReader_OneMarkRepeated_IsReadInTimeWithItsLength(t *testing.T) {
	const limit = 8 * time.Second
	for _, mark := range []string{"- ", "*a_ ", "~~a ~b", "\\``\n", "[a](", "[a](<b", "\n][", "[a]: b\n"} {
		body := strings.Repeat(mark, 250_000/len(mark)) + "a\n" + strings.Repeat("a\n", 2_500)
		for name, read := range map[string]func(){"as a body": func() { MarkdownToDoc(body) }, "for its code": func() { codeIn(body) }} {
			t.Run(mark+name, func(t *testing.T) {
				done := make(chan struct{})
				go func() {
					defer close(done)
					read()
				}()
				select {
				case <-done:
				case <-time.After(limit):
					t.Errorf("it takes a fraction of a second, and took over %s", limit)
				}
			})
		}
	}
}

func TestReader_WhatLooksDeepInCodeOrIsNoList_StaysWhole(t *testing.T) {
	t.Parallel()
	deep := strings.Repeat(">", 300) + " " + strings.Repeat("- ", 300) + "end"
	number := strings.Repeat("1234567890. ", 300) + "end"
	for name, md := range map[string]string{
		"fenced code":         "```\n" + deep + "\n```",
		"indented code":       "    " + deep,
		"html":                "<pre>\n" + deep + "\n</pre>",
		"too long for a list": number,
	} {
		want := deep
		if name == "too long for a list" {
			want = number
		}
		assert.Contains(t, PlainText(Normalize(md)), want, name)
	}
}

func TestReader_PastItsLimits_KeepsTheTextAsWritten(t *testing.T) {
	t.Parallel()
	for _, mark := range []string{"*a* ", "~~a~~ ", "[a](b ", "[a]: b\n"} {
		body := strings.Repeat(mark, 30_000) + "end"
		text := PlainText(Normalize(body))
		assert.GreaterOrEqual(t, strings.Count(text, "a"), 30_000, mark)
		assert.Contains(t, text, "end", mark)
	}
}

func TestCodeIn_AfterAListThousandsDeep_StillFindsTheCode(t *testing.T) {
	t.Parallel()
	md := strings.Repeat("- ", 6000) + "x\n\n`@sam` @sam"
	require.Len(t, codeIn(md), 1)
	assert.Equal(t, "@sam", md[codeIn(md)[0].Start:codeIn(md)[0].Stop])
}

// A document from a newer editor, or one sent over the API, may hold marks this version does not know. Reading it panicked,
// so an agent got an internal error for every doc or ticket with one.
func TestToMarkdown_AMarkItDoesNotKnow_LeavesTheTextAsItIs(t *testing.T) {
	t.Parallel()
	text := func(s string, marks ...string) Node {
		n := Node{Type: "text", Text: s}
		for _, m := range marks {
			n.Marks = append(n.Marks, Mark{Type: m})
		}
		return n
	}
	for want, line := range map[string][]Node{
		"plain marked":    {text("plain "), text("marked", "highlight")},
		"plainmarked":     {text("plain"), text("marked", "highlight")},
		"**bold.**&#97;b": {text("bold.", "bold"), text("ab", "highlight")},
		"a **bold** b":    {text("a "), text("bold", "highlight", "bold"), text(" b", "highlight")},
		"a `code`":        {text("a "), text("code", "highlight", "code")},
	} {
		assert.Equal(t, want, ToMarkdown(MarshalJSON(&Doc{Type: "doc", Content: []Node{{Type: "paragraph", Content: line}}})))
	}
}
