// Package transcripts turns a call into text while someone has notes switched on: who is heard and who is left out, the
// transcript it leaves, and the address that turns speech into text (ADR 0555, 0556, 0557).
package transcripts

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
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
}

// Running is notes switched on right now.
type Running struct {
	TranscriptID  string    `json:"transcript_id"`
	StartedBy     string    `json:"started_by"`
	StartedByName string    `json:"started_by_name"`
	StartedAt     time.Time `json:"started_at"`
	// SentTo is the host the sound goes to.
	SentTo   string `json:"sent_to"`
	Readers  string `json:"readers"`
	Standing string `json:"standing"`
}

// SpeechService is the address that turns speech into text, with its key.
type SpeechService struct {
	URL       string
	Model     string
	Key       string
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

func (s SpeechService) origin() string {
	u, err := url.Parse(s.URL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

const (
	maxURL   = 500
	maxModel = 200
	maxKey   = 2000
	// endpoint is where the OpenAI format takes a file, under the address's base.
	endpoint     = "/audio/transcriptions"
	defaultModel = "whisper-1"
)

// clean trims the fields, takes the full endpoint for its base, and refuses what is no base address.
func (s SpeechService) clean() (SpeechService, error) {
	s.URL = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(s.URL), "/"), endpoint), "/")
	s.Model, s.Key = cmp.Or(strings.TrimSpace(s.Model), defaultModel), strings.TrimSpace(s.Key)
	u, err := url.Parse(s.URL)
	if err != nil || len(s.URL) > maxURL || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return s, fmt.Errorf("%w: the address is an http or https base such as https://speech.example.com/v1, with no sign-in or query in it", apperrs.ErrInvalid)
	}
	if len(s.Model) > maxModel || len(s.Key) > maxKey || strings.ContainsAny(s.Model+s.Key, "\r\n\x00") {
		return s, fmt.Errorf("%w: the model or the key is not one line of a usual length", apperrs.ErrInvalid)
	}
	return s, nil
}
