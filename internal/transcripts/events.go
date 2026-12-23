package transcripts

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// Topics published by the transcripts domain.
const (
	TopicNotesChanged  = "call_notes.changed"
	TopicNotesReady    = "call_notes.ready"
	TopicSpeechChanged = "instance.speech_service_changed"
)

// Topics lists every topic this package publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicNotesChanged, Payload: NotesChangedEvent{}, Description: "Notes were switched on or off in a call, or a call's transcript was deleted."},
		{Name: TopicNotesReady, Payload: NotesReadyEvent{}, Description: "A call's transcript is complete: the last speech sent has come back as text."},
		{Name: TopicSpeechChanged, Payload: SpeechChangedEvent{}},
	}
}

// NotesChangedEvent is TopicNotesChanged's payload; it never carries what anyone said.
type NotesChangedEvent struct {
	ConversationID string `json:"conversation_id"`
	TranscriptID   string `json:"transcript_id"`
	Running        bool   `json:"running" jsonschema:"Whether notes are on in the conversation's call now."`
	MembersOnly    bool   `json:"members_only" jsonschema:"Always set: a call's notes are never delivered to integrations or automations."`
}

// NotesReadyEvent is TopicNotesReady's payload; it never carries what anyone said.
type NotesReadyEvent struct {
	ConversationID string    `json:"conversation_id"`
	TranscriptID   string    `json:"transcript_id"`
	MeetingID      string    `json:"meeting_id,omitempty" jsonschema:"The meeting whose people read the transcript; without one the conversation's readers do."`
	StartedBy      string    `json:"started_by" jsonschema:"Who switched the notes on."`
	StartedAt      time.Time `json:"started_at"`
	EndedAt        time.Time `json:"ended_at"`
	Lines          int       `json:"lines" jsonschema:"How many stretches of speech the transcript holds."`
	MembersOnly    bool      `json:"members_only" jsonschema:"Always set: a call's notes are never delivered to integrations or automations."`
}

// SpeechChangedEvent is TopicSpeechChanged's payload; the address and the key stay out.
type SpeechChangedEvent struct {
	Set       bool      `json:"set" jsonschema:"Whether the instance has an address that turns speech into text."`
	ChangedBy string    `json:"changed_by"`
	ChangedAt time.Time `json:"changed_at"`
}

func changed(t Transcript, running bool) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicNotesChanged, Payload: NotesChangedEvent{
		ConversationID: t.ConversationID, TranscriptID: t.ID, Running: running, MembersOnly: true,
	}}
}
