package richtext

import (
	"strings"
	"testing"
)

func codeRuns(nodes []Node) []string {
	var out []string
	for _, n := range nodes {
		for _, m := range n.Marks {
			if m.Type == "code" {
				out = append(out, n.Text)
			}
		}
		out = append(out, codeRuns(n.Content)...)
	}
	return out
}

// FuzzCodeSpan_ReadsBackAsTheSameText holds a code run to its exact text through a save: backticks, edge spaces and
// markdown punctuation inside a span once escaped, broke the fence or gained a backslash on every save.
func FuzzCodeSpan_ReadsBackAsTheSameText(f *testing.F) {
	for _, seed := range []string{"ticket_list", "*args", "C:\\path", "a`b_c", "`x_y`", "  a_b  ", "`", "``", "a``b", " a", "x ", "a|b"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if text == "" || strings.ContainsAny(text, "\n\r\x00") || strings.TrimSpace(text) == "" || !isPlain(text) {
			return
		}
		doc := &Doc{Type: "doc", Content: []Node{{Type: "paragraph", Content: []Node{
			{Type: "text", Text: "x "},
			{Type: "text", Text: text, Marks: []Mark{{Type: "code"}}},
			{Type: "text", Text: " y"},
		}}}}
		body, err := MarshalJSON(doc)
		if err != nil {
			t.Fatal(err)
		}
		for round := range 3 {
			md, err := ToMarkdown(body)
			if err != nil {
				t.Fatal(err)
			}
			body, err = Normalize(md)
			if err != nil {
				t.Fatal(err)
			}
			back, _ := UnmarshalJSON(body) //nolint:errcheck // Normalize accepted it, and an empty read fails the check below
			got := codeRuns(back.Content)
			if len(got) != 1 || got[0] != text {
				t.Fatalf("round %d: markdown %q read back code runs %q, want [%q]", round, md, got, text)
			}
		}
	})
}

func isPlain(s string) bool {
	for _, r := range s {
		if r < ' ' || r > '~' {
			return false
		}
	}
	return true
}
