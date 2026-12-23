package transcripts

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Repo stores transcripts, who left themselves out, and the speech address; every write carries its events for the outbox.
type Repo interface {
	Insert(ctx context.Context, t Transcript, evts ...eventbus.OutboxEvent) error
	// Get returns one transcript, or ErrNotFound.
	Get(ctx context.Context, id string) (Transcript, error)
	// OfConversation pages a conversation's transcripts that belong to no meeting, newest first.
	OfConversation(ctx context.Context, conversationID string, w paging.Window) ([]Transcript, int, error)
	// OfMeeting pages a meeting's transcripts, newest first.
	OfMeeting(ctx context.Context, meetingID string, w paging.Window) ([]Transcript, int, error)
	// End records when and why notes stopped; one that is gone or ended already stores no event.
	End(ctx context.Context, id string, at time.Time, reason string, leftOut int, evts ...eventbus.OutboxEvent) error
	// Ready closes a transcript once nothing more is coming, with the event ready makes of how many lines it holds.
	Ready(ctx context.Context, id string, at time.Time, missed, leftOut int, ready func(lines int) eventbus.OutboxEvent) error
	// CutOff ends every transcript, and fails every summary, a stopped server left open, with the events cut makes of each.
	CutOff(ctx context.Context, at time.Time, reason string, cut func(Transcript) []eventbus.OutboxEvent) error
	// Delete removes a transcript with its lines, or ErrNotFound.
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// Purge removes the transcripts and opt-outs older than before, and says how many transcripts went; one with a summary
	// loses its lines alone.
	Purge(ctx context.Context, before time.Time) (int64, error)

	// BeginSummary marks a summary as being written for userID; ErrConflict while another one is.
	BeginSummary(ctx context.Context, id, userID string, at time.Time, evts ...eventbus.OutboxEvent) error
	// EndSummary stores how it went; empty text keeps the one before. One that was cleared or deleted meanwhile stores
	// nothing, and says so.
	EndSummary(ctx context.Context, id string, s Summary, evts ...eventbus.OutboxEvent) (stored bool, err error)
	// PutInNotes stores how a finished summary reached the meeting's call notes: s's state, error and Edited.
	PutInNotes(ctx context.Context, id string, s Summary) error
	// Clearing lists the summaries an opt-out took away that may still stand in call notes, with their text.
	Clearing(ctx context.Context) ([]Transcript, error)
	// Cleared drops such a summary's text for good; edited is whether people had changed it in the call notes.
	Cleared(ctx context.Context, id string, edited bool, at time.Time, evts ...eventbus.OutboxEvent) error

	// AddLine stores one stretch of speech, unless its speaker left themselves out or the transcript is gone.
	AddLine(ctx context.Context, transcriptID string, l Line) error
	// Lines pages a transcript's lines in the order they were spoken.
	Lines(ctx context.Context, transcriptID string, w paging.Window) ([]Line, int, error)

	// Newest is a conversation's last transcript, a meeting's too, or ErrNotFound; the server's own look, so unchecked.
	Newest(ctx context.Context, conversationID string) (Transcript, error)
	// OptOut keeps userID out of the room's notes for its whole life and drops what the transcripts of it hold of them; one
	// that was complete counts them as left out from then on. It takes away the summaries written, or being written, from
	// their words, and returns those for Cleared.
	OptOut(ctx context.Context, conversationID, roomSID, userID string, at time.Time) (clearing []Transcript, err error)
	// MoveRoom has a conversation's transcripts and opt-outs of one room be of another, both or neither.
	MoveRoom(ctx context.Context, conversationID, from, to string) error
	// NewestOptOut is the room of a conversation's last opt-out and when that was, or when the notes it was made in ended
	// if their transcript was deleted. It skips a room whose call was over; ErrNotFound without one.
	NewestOptOut(ctx context.Context, conversationID string) (roomSID string, at time.Time, err error)
	// OptedOut lists who left themselves out of the room's notes.
	OptedOut(ctx context.Context, roomSID string) ([]string, error)

	// SpeechService returns the zero value when the instance has none.
	SpeechService(ctx context.Context) (SpeechService, error)
	// SetSpeechService replaces it; the zero value removes it.
	SetSpeechService(ctx context.Context, s SpeechService, evts ...eventbus.OutboxEvent) error
}
