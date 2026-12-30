package chat

import (
	"encoding/json"
	"strings"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/richtext"
)

// previewRunes is the most a conversation list shows of its newest message.
const previewRunes = 140

// previewSource is how much of a body is parsed for those runes: a list parses one per conversation, and long ones cost most.
const previewSource = 600

// cardFence begins a question's or a secret request's body, whose JSON the clients draw as a card (internal/agent/turns.go).
const cardFence = "```nexul-"

// previewLine is a message's body as one plain line, or its first file's name when it holds no text; empty with neither.
func previewLine(body string) string {
	if card, ok := strings.CutPrefix(body, cardFence); ok {
		body = cardText(card)
	}
	doc := richtext.MarkdownToDoc(cut(body, previewSource))
	if line := oneLine(richtext.Snippet(richtext.MarshalJSON(doc), previewRunes)); line != "" {
		return line
	}
	// The composer writes every file as an image whose alt text is the file's name.
	for _, n := range doc.Content {
		if name, _ := n.Attrs["alt"].(string); n.Type == "image" && name != "" {
			return oneLine(name)
		}
	}
	return ""
}

func oneLine(s string) string { return cut(strings.Join(strings.Fields(s), " "), previewRunes) }

func cut(s string, runes int) string {
	r := []rune(s)
	return string(r[:min(len(r), runes)])
}

func cardText(card string) string {
	_, raw, _ := strings.Cut(card, "\n")
	var asked struct {
		Label     string                 `json:"label"`
		Questions []harness.QuestionItem `json:"questions"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSuffix(raw, "\n```")), &asked); err != nil {
		return ""
	}
	if len(asked.Questions) > 0 {
		return asked.Questions[0].Text
	}
	return asked.Label
}
