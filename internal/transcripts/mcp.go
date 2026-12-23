package transcripts

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type transcriptListIn struct {
	ID             string `json:"id,omitempty" jsonschema:"Read this transcript."`
	ConversationID string `json:"conversation_id,omitempty" jsonschema:"From conversation_list."`
	MeetingID      string `json:"meeting_id,omitempty" jsonschema:"From meeting_list."`
	mcptool.PageArgs
}

// readingResult is a transcript as the model reads it; its lines are fenced by the adapter's list (ADR 0412).
type readingResult struct {
	Transcript
	Lines      []lineResult `json:"lines"`
	Total      int          `json:"total"`
	HasMore    bool         `json:"has_more"`
	NextOffset int          `json:"next_offset,omitempty"`
}

type lineResult struct {
	At   string `json:"at"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// MCPTools returns the one tool that reads transcripts; switching notes and deleting them is a person's, in a browser.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{mcptool.New("transcript_list", "List call transcripts",
		"Lists the transcripts of a conversation's or a meeting's calls. With id it reads one, in the order spoken. left_out counts people it leaves out.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in transcriptListIn) (any, error) {
			if in.ID == "" {
				items, total, err := s.List(ctx, in.ConversationID, in.MeetingID, in.Window())
				if err != nil {
					return nil, err
				}
				return mcptool.PageOf(items, total, in.Window()), nil
			}
			t, err := s.Read(ctx, in.ID, in.Window())
			if err != nil {
				return nil, err
			}
			lines := make([]lineResult, len(t.Lines))
			for i, l := range t.Lines {
				lines[i] = lineResult{At: l.SpokenAt.Format("15:04:05"), Name: l.Name, Text: l.Text}
			}
			page := mcptool.PageOf(lines, t.Total, in.Window())
			return readingResult{Transcript: t.Transcript, Lines: lines, Total: page.Total, HasMore: page.HasMore, NextOffset: page.NextOffset}, nil
		}).With(mcptool.Only("id"))}
}
