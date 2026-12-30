// Package chat implements the chat domain core: conversations, messages, and per-user unread state.
package chat

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
)

// Kind is a conversation's shape.
type Kind string

const (
	KindChannel       Kind = "channel"
	KindDM            Kind = "dm"
	KindChannelThread Kind = "channel_thread"
	KindTicketThread  Kind = "ticket_thread"
	KindDocThread     Kind = "doc_thread"
	// KindInterviewThread is a project's interview conversation, where the Interview play asks its questions.
	KindInterviewThread Kind = "interview_thread"
	// KindStackThread is a stack's conversation, where a stack play's runs report.
	KindStackThread Kind = "stack_thread"
	// KindVoiceChannel is a real conversation like any channel; internal/voice owns the LiveKit side.
	KindVoiceChannel Kind = "voice_channel"
)

func (k Kind) valid() bool {
	switch k {
	case KindChannel, KindDM, KindChannelThread, KindTicketThread, KindDocThread, KindInterviewThread, KindStackThread, KindVoiceChannel:
		return true
	}
	return false
}

// GeneralChannelName is the fixed, auto-created default channel every workspace gets.
const GeneralChannelName = "general"

// AgentHandle is the fixed @Agent mention target; never a real user id.
const AgentHandle = "Agent"

// Conversation is one channel, DM, channel thread, or ticket thread.
type Conversation struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Kind        Kind   `json:"kind"`
	// Name is the channel display name (as typed, e.g. "general"); empty for every other kind.
	Name string `json:"name,omitempty"`
	// TicketID is set only for KindTicketThread; the unique index on it enforces one thread per ticket.
	TicketID string `json:"ticket_id,omitempty"`
	// DocID is set only for KindDocThread; the unique index on it enforces one thread per doc.
	DocID string `json:"doc_id,omitempty"`
	// DocTitle is the doc's title, filled only on a conversation list so a doc thread is titled without fetching its doc.
	DocTitle string `json:"doc_title,omitempty" jsonschema:"A doc thread's doc title, set only on the conversation list."`
	// TicketKey and TicketTitle name a ticket thread's ticket, filled only on a conversation list, for the same reason.
	TicketKey   string `json:"ticket_key,omitempty" jsonschema:"A ticket thread's ticket key, set only on the conversation list."`
	TicketTitle string `json:"ticket_title,omitempty" jsonschema:"A ticket thread's ticket title, set only on the conversation list."`
	// The Last fields describe the newest message that is not deleted, filled only on a conversation list.
	LastMessageAt *time.Time `json:"last_message_at,omitempty" jsonschema:"When the newest message was posted, set only on the conversation list."`
	LastMessage   string     `json:"last_message,omitempty" jsonschema:"The newest message as one plain line, set only on the conversation list."`
	LastAuthorID  string     `json:"last_author_id,omitempty" jsonschema:"Who posted the newest message, set only on the conversation list."`
	// LastAuthorKind says whose LastAuthorID is, since the Agent posts under the id of the person it answers for.
	LastAuthorKind AuthorKind `json:"last_author_kind,omitempty" jsonschema:"The newest message's author_kind, set only on the conversation list."`
	LastAuthorName string     `json:"last_author_name,omitempty" jsonschema:"The name a bot's or an outsider's newest message shows, set only on the conversation list."`
	// ProjectID is set for KindInterviewThread, where the unique index on it enforces one interview thread per project,
	// and for KindStackThread, to the stack's project.
	ProjectID string `json:"project_id,omitempty"`
	// StackID is set only for KindStackThread; the unique index on it enforces one thread per stack.
	StackID string `json:"stack_id,omitempty"`
	// ParentMessageID is set only for KindChannelThread; no create use-case sets it yet.
	ParentMessageID string    `json:"parent_message_id,omitempty"`
	CreatedBy       string    `json:"created_by"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	// General marks a workspace's #general, which may be renamed but never deleted, and is always public.
	General bool `json:"general,omitempty"`
	// Private marks a channel only its members read (ADR 0098); its members are its ParticipantIDs.
	Private bool `json:"private"`
	// TicketProjectID is the project of a ticket thread's ticket, filled by the lists, which decide by it who reads which.
	TicketProjectID string `json:"-"`
	// AgentThreadID is the durable T3 thread id, reused across mentions; internal to the agent pipeline.
	AgentThreadID string `json:"-"`
	// AgentSyncedAt is how far the agent pipeline has sent history as turn context; only later messages are new.
	AgentSyncedAt time.Time `json:"-"`
	// AgentSeen is the newest harness turn Nexul saw end on AgentThreadID; a later one there is followed (ADR 0127).
	AgentSeen string `json:"-"`
	// ParticipantIDs is populated for a DM and a private channel; a public channel's readers are implicit.
	ParticipantIDs []string `json:"participant_ids,omitempty"`
}

// MembersOnly reports a conversation read by its members alone: a DM or a private channel.
func (c *Conversation) MembersOnly() bool {
	return c.Kind == KindDM || c.Private
}

// MentionKind labels a parsed mention's target.
type MentionKind string

const (
	MentionUser  MentionKind = "user"
	MentionAgent MentionKind = "agent"
)

// Mention is one @-mention parsed from a message body; resolving a handle to a live account is the picker's job.
type Mention struct {
	Kind   MentionKind `json:"kind"`
	Handle string      `json:"handle"`
}

// AuthorKind distinguishes how a message renders; AuthorID is a real user id for every kind but a bot (ADR 0129).
type AuthorKind string

const (
	AuthorUser   AuthorKind = "user"
	AuthorAgent  AuthorKind = "agent"
	AuthorSystem AuthorKind = "system"
	// AuthorBot is a bot's post through its webhook URL; AuthorID is the bot's id, not a user's.
	AuthorBot AuthorKind = "bot"
	// AuthorExternal is someone outside Nexul, such as a GitHub commenter; AuthorID names them on their host, and
	// AuthorName, AuthorAvatarURL and Via keep who they were and where.
	AuthorExternal AuthorKind = "external"
)

// ViaEmail is the via of a comment that arrived as a reply by email, or of a bot's post of mail sent to its address.
const ViaEmail = "email"

// Message is one chat message: markdown body, own edit/delete, a nullable attachment door.
type Message struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	AuthorID       string     `json:"author_id"`
	AuthorKind     AuthorKind `json:"author_kind"`
	Body           string     `json:"body"`
	Mentions       []Mention  `json:"mentions"`
	// AttachmentID is set only on a note: the conversation file holding the note's markdown (ADR 0108).
	AttachmentID string     `json:"attachment_id,omitempty"`
	EditedAt     *time.Time `json:"edited_at,omitempty"`
	// DeletedAt marks a soft delete; the row stays so surrounding messages keep their order.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	// Reactions are filled on reads, in the order each emoji was first used; a deleted message has none.
	Reactions []Reaction `json:"reactions,omitempty"`
	// Handoffs is the work an Agent reply handed to other agents (ADR 0116); nil on any other message.
	Handoffs []Handoff `json:"handoffs,omitempty"`
	// Via names the harness its author wrote it in, such as T3, when it was relayed from there, or email for a reply by
	// email; empty when written in Nexul.
	Via string `json:"via,omitempty"`
	// AuthorName and AuthorAvatarURL are what a bot or external message showed when posted, kept through any rename.
	AuthorName      string `json:"author_name,omitempty"`
	AuthorAvatarURL string `json:"author_avatar_url,omitempty"`
	// Embeds are a bot message's embeds as the sender posted them, JSON chat stores without reading.
	Embeds json.RawMessage `json:"embeds,omitempty"`
	// TicketID is the ticket made from the message (ADR 0262), cleared when that ticket is deleted.
	TicketID string `json:"ticket_id,omitempty"`
	// TicketKey and TicketTitle name that ticket, filled only on a message list and only for a caller who reads it, so
	// a thread shows its tickets without a read per message; the key is empty in a project with no prefix.
	TicketKey   string `json:"ticket_key,omitempty" jsonschema:"The key of the ticket made from the message, such as REF-102, set only on a message list for a caller who reads that ticket, and empty in a project with no prefix."`
	TicketTitle string `json:"ticket_title,omitempty" jsonschema:"The title of the ticket made from the message, set only on a message list for a caller who reads that ticket."`
	// Anchor is the doc text a doc comment is about, found again by its words as the doc changes (ADR 0286).
	Anchor string `json:"anchor,omitempty"`
	// DiffLine is the line of a pull request's diff a ticket-thread message is about (ADR 0381).
	DiffLine *DiffLine `json:"diff_line,omitempty"`
	// ReplyTo is the doc comment a reply answers.
	ReplyTo    string     `json:"reply_to,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	ResolvedBy string     `json:"resolved_by,omitempty"`
	// Ask is set on a question one member's agent asked another's (ADR 0302), with Via ask.
	Ask *Ask `json:"ask,omitempty"`
}

// Handoff is work an Agent reply handed to another agent, as the reply stores it and the live stream pushes it.
type Handoff struct {
	ID     string        `json:"id"`
	Driver string        `json:"driver"`
	Model  string        `json:"model"`
	Title  string        `json:"title"`
	Prompt string        `json:"prompt"`
	State  string        `json:"state"`
	Reply  string        `json:"reply"`
	Steps  []HandoffStep `json:"steps"`
}

// HandoffStep is one step of a handed-off agent's conversation, shaped like a trail step.
type HandoffStep struct {
	Kind    harness.ActivityKind `json:"kind"`
	CallID  string               `json:"call_id,omitempty"`
	Tool    string               `json:"tool,omitempty"`
	Summary string               `json:"summary"`
	Detail  string               `json:"detail,omitempty"`
	At      time.Time            `json:"at"`
}

// NewHandoff is h as chat stores and pushes it.
func NewHandoff(h harness.Handoff) Handoff {
	steps := make([]HandoffStep, 0, len(h.Steps))
	for _, a := range h.Steps {
		steps = append(steps, HandoffStep(a))
	}
	return Handoff{ID: h.ID, Driver: h.Driver, Model: h.Model, Title: h.Title, Prompt: h.Prompt, State: h.State, Reply: h.Reply, Steps: steps}
}

// Reaction is one emoji on a message and the people who reacted with it, earliest first.
type Reaction struct {
	Emoji   string   `json:"emoji"`
	UserIDs []string `json:"user_ids"`
}

// NoteFileInput is the markdown file a note carries, as posted; Name is forced to end in .md.
type NoteFileInput struct {
	Name     string `json:"name"`
	Markdown string `json:"markdown"`
}

// NoteFile is a note's markdown file, stored as an attachment owned by the note's conversation (ADR 0108).
type NoteFile struct {
	ID       string
	Name     string
	Markdown string
}

// TicketNotes is a ticket's notes and the thread holding them, empty when the ticket has no thread yet.
type TicketNotes struct {
	ConversationID string     `json:"conversation_id"`
	Notes          []*Message `json:"notes"`
}

// DocComments is a doc's comments and the thread holding them, empty when the doc has no thread yet.
type DocComments struct {
	ConversationID string     `json:"conversation_id"`
	Comments       []*Message `json:"comments"`
}

// mentionPattern matches a login-shaped @token not inside a word, so an email's domain is no mention; it doesn't validate against real workspace members.
// A login can be a whole email address, as an account signed in with Google or Discord has.
var mentionPattern = regexp.MustCompile(`(?:^|[^\w.])@([\w-]+(?:[\w.+-]*@[\w-]+(?:\.[\w-]+)+)?)`)

// ParseMentions extracts @user and @Agent tokens; "agent" matches case-insensitively but stores as AgentHandle.
func ParseMentions(body string) []Mention {
	matches := mentionPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	mentions := make([]Mention, 0, len(matches))
	for _, m := range matches {
		handle := m[1]
		key := strings.ToLower(handle)
		if seen[key] {
			continue
		}
		seen[key] = true
		if key == strings.ToLower(AgentHandle) {
			mentions = append(mentions, Mention{Kind: MentionAgent, Handle: AgentHandle})
			continue
		}
		mentions = append(mentions, Mention{Kind: MentionUser, Handle: handle})
	}
	return mentions
}

// Repeat is how often a scheduled message posts again.
type Repeat string

const (
	RepeatNone    Repeat = "none"
	RepeatDaily   Repeat = "daily"
	RepeatWeekly  Repeat = "weekly"
	RepeatMonthly Repeat = "monthly"
)

// valid says r is one of the repeats a scheduled message takes.
func (r Repeat) valid() bool {
	return r == RepeatNone || r == RepeatDaily || r == RepeatWeekly || r == RepeatMonthly
}

// ScheduledMessage is a message its author wrote to post in a conversation later, once or on a repeat; only the
// author sees it until it posts.
type ScheduledMessage struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	AuthorID       string `json:"author_id"`
	Body           string `json:"body"`
	// StartsAt is the first send, which a repeat steps from so a monthly one on the 31st keeps its day.
	StartsAt time.Time `json:"starts_at"`
	SendAt   time.Time `json:"send_at"`
	// Missed is a message whose one send passed while its author's account was closed: SendAt says when, and it is never
	// sent until its author picks a new time or sends it now.
	Missed  bool   `json:"missed,omitempty"`
	Repeats Repeat `json:"repeats"`
	// Timezone is where a repeat keeps its clock time across daylight saving.
	Timezone  string    `json:"timezone"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// maxRepeatSteps bounds the walk to the next send, so a schedule far in the past never loops for long.
const maxRepeatSteps = 5000

// NextAfter is the repeat's first send after t, in order from StartsAt, leaving out a month without its day; ok is
// false when it does not repeat.
func (m *ScheduledMessage) NextAfter(t time.Time) (time.Time, bool) {
	if m.Repeats == RepeatNone || !m.Repeats.valid() {
		return time.Time{}, false
	}
	loc, err := time.LoadLocation(m.Timezone)
	if err != nil {
		loc = time.UTC
	}
	start := m.StartsAt.In(loc)
	k := m.firstStep(t)
	for steps := 0; steps < maxRepeatSteps; k, steps = k+1, steps+1 {
		s, ok := m.slot(start, k)
		if ok && s.After(t) {
			return s.UTC(), true
		}
	}
	return time.Time{}, false
}

// slot is the kth send, stepped in the schedule's own timezone so it keeps its clock time; ok is false for a month
// without the day it started on.
func (m *ScheduledMessage) slot(start time.Time, k int) (time.Time, bool) {
	switch m.Repeats {
	case RepeatDaily:
		return start.AddDate(0, 0, k), true
	case RepeatWeekly:
		return start.AddDate(0, 0, 7*k), true
	}
	s := start.AddDate(0, k, 0)
	return s, s.Day() == start.Day()
}

// firstStep is a step at or before the first send after t, skipping a long past without walking it.
func (m *ScheduledMessage) firstStep(t time.Time) int {
	behind := t.Sub(m.StartsAt)
	if behind <= 0 {
		return 0
	}
	day := 24 * time.Hour
	step := map[Repeat]time.Duration{RepeatDaily: day, RepeatWeekly: 7 * day, RepeatMonthly: 31 * day}[m.Repeats]
	return max(int(behind/step)-1, 0)
}
