// Package transcripts turns a call into text while someone has notes switched on: who is heard and who is left out, the
// transcript it leaves, and the address that turns speech into text (ADR 0555, 0556, 0557).
package transcripts

import (
	"net/url"
	"time"

	"github.com/otal-labs/nexul/internal/platform/modelservice"
)

const (
	// NoticeWait is how long after a person sees the notice their microphone stays unheard.
	NoticeWait = 15 * time.Second
	// Retention is how long a transcript is kept.
	Retention = 90 * 24 * time.Hour
	// maxLine bounds one stretch of speech, far above what 30 seconds hold, whatever the address answers.
	maxLine = 4000
)

// Why notes ended.
const (
	EndSwitchedOff = "switched_off"
	EndCallOver    = "call_over"
	EndSpeech      = "speech_unavailable"
	EndSettings    = "speech_changed"
	EndRestart     = "restart"
	// EndConnection is the note taker losing the call, which may go on without it.
	EndConnection = "connection_lost"
)

// Transcript is what one switch-on of notes wrote down; its lines are read apart.
type Transcript struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	MeetingID      string     `json:"meeting_id,omitempty"`
	RoomSID        string     `json:"-"`
	SentTo         string     `json:"sent_to"`
	StartedBy      string     `json:"started_by"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
	ReadyAt        *time.Time `json:"ready_at,omitempty"`
	EndReason      string     `json:"end_reason,omitempty"`
	// LeftOut counts the people in the call none of whose words are here, never who they were.
	LeftOut int `json:"left_out"`
	// Missed counts the stretches of speech that never came back as text.
	Missed int `json:"missed"`
	// SummaryAgent says the call's notice told everyone that StartedBy's agent gets the transcript; without it none does.
	SummaryAgent bool     `json:"summary_agent"`
	Summary      *Summary `json:"summary,omitempty"`
}

// Where a summary stands.
const (
	SummaryWriting = "writing"
	SummaryDone    = "done"
	SummaryFailed  = "failed"
	// SummaryClearing is one an opt-out took away that is still to go from the call notes; readers see it as cleared.
	SummaryClearing = "clearing"
	SummaryCleared  = "cleared"
)

// Summary is what an agent wrote from a transcript, on By's own computer. Text is the last one that worked, also while
// another is being written.
type Summary struct {
	State string    `json:"state"`
	Text  string    `json:"text,omitempty"`
	Error string    `json:"error,omitempty"`
	By    string    `json:"by"`
	At    time.Time `json:"at"`
	// Edited says people changed an earlier summary of this call in the call notes.
	Edited bool `json:"-"`
	// MayRemain says that somebody left themselves out after that, so the call notes may still hold what they said.
	MayRemain bool `json:"may_remain,omitempty"`
}

// Line is one stretch of one person's speech as text.
type Line struct {
	ID       string    `json:"id"`
	UserID   string    `json:"user_id"`
	Name     string    `json:"name"`
	SpokenAt time.Time `json:"spoken_at"`
	Text     string    `json:"text"`
}

// Reading is a transcript with one window of its lines.
type Reading struct {
	Transcript
	Lines     []Line `json:"lines"`
	Total     int    `json:"total"`
	CanDelete bool   `json:"can_delete"`
	// CanSummarise says the workspace's summary play is on and the caller may run it.
	CanSummarise bool `json:"can_summarise"`
}

// Who reads a running call's transcript, as the notice names them.
const (
	ReadersMeeting      = "meeting"
	ReadersConversation = "conversation"
)

// Where the caller stands in running notes.
const (
	// StandingUnseen is someone whose page has not said it shows the notice; nothing of theirs is heard.
	StandingUnseen = "unseen"
	// StandingWaiting is inside the 15 seconds after they saw it.
	StandingWaiting  = "waiting"
	StandingIncluded = "included"
	StandingLeftOut  = "left_out"
)

// State is a conversation's call notes as one person sees them now.
type State struct {
	// Available says the Owner has set an address, so notes can be switched on.
	Available bool     `json:"available"`
	Running   *Running `json:"running"`
	// MayRemain answers an opt-out alone: a summary with the caller's words was edited in the call notes, and stands there.
	MayRemain bool `json:"may_remain,omitempty"`
}

// Running is notes switched on right now.
type Running struct {
	TranscriptID  string    `json:"transcript_id"`
	StartedBy     string    `json:"started_by"`
	StartedByName string    `json:"started_by_name"`
	StartedAt     time.Time `json:"started_at"`
	// SentTo is the host the sound goes to.
	SentTo  string `json:"sent_to"`
	Readers string `json:"readers"`
	// SummaryAgent says StartedBy's agent gets the transcript, which the notice has to say.
	SummaryAgent bool   `json:"summary_agent"`
	Standing     string `json:"standing"`
}

// SpeechService is the address that turns speech into text, with its key.
type SpeechService struct {
	modelservice.Settings
	UpdatedBy string
	UpdatedAt time.Time
}

// Set says the instance has one.
func (s SpeechService) Set() bool { return s.URL != "" }

// Host is where the sound goes, as the notice names it.
func (s SpeechService) Host() string {
	u, err := url.Parse(s.URL)
	if err != nil {
		return ""
	}
	return u.Host
}
