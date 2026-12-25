package calendar

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// Topics published by the calendar domain.
const (
	TopicMeetingCreated   = "meeting.created"
	TopicMeetingUpdated   = "meeting.updated"
	TopicMeetingCancelled = "meeting.cancelled"
	TopicMeetingRestored  = "meeting.restored"
	TopicMeetingReplied   = "meeting.replied"
	TopicCallNotesSaved   = "meeting.call_notes_saved"
	TopicReminderDue      = "meeting.reminder_due"
	TopicDueDateReminder  = "due_date.reminder_due"
	// TopicFeedChanged is a person's feed address made, reset or turned off, so their other devices stop showing the old one.
	TopicFeedChanged = "calendar.feed_changed"
	// TopicBookingPageChanged is a person's own booking page saved, so their other tabs show it as it is.
	TopicBookingPageChanged = "calendar.booking_page_changed"
)

// Topics returns every topic the calendar domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicMeetingCreated, Payload: MeetingEvent{}},
		{Name: TopicMeetingUpdated, Payload: MeetingEvent{}},
		{Name: TopicMeetingCancelled, Payload: MeetingEvent{}},
		{Name: TopicMeetingRestored, Payload: MeetingEvent{}},
		{Name: TopicMeetingReplied, Payload: ReplyEvent{}},
		{Name: TopicCallNotesSaved, Payload: CallNotesEvent{}},
		{Name: TopicReminderDue, Payload: ReminderEvent{}},
		{Name: TopicDueDateReminder, Payload: DueDateReminderEvent{}},
		{Name: TopicFeedChanged, Payload: FeedChangedEvent{}, Description: "A person's calendar feed address was made, reset or turned off; the address itself stays out."},
		{Name: TopicBookingPageChanged, Payload: BookingPageChangedEvent{}, Description: "A person saved the page visitors book a call with them on."},
	}
}

// FeedChangedEvent names whose calendar feed changed, never its address.
type FeedChangedEvent struct {
	UserID string `json:"user_id" jsonschema:"The person whose feed changed."`
	On     bool   `json:"on" jsonschema:"Whether they have a feed now; a reset is on, with a new address."`
}

func feedChanged(userID string, on bool) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFeedChanged, Payload: FeedChangedEvent{UserID: userID, On: on}}
}

// BookingPageChangedEvent names whose booking page was saved, and nothing on it.
type BookingPageChangedEvent struct {
	UserID string `json:"user_id" jsonschema:"The person whose page changed."`
}

// MeetingRef is a meeting event's identity, everything but its notes and invitees.
type MeetingRef struct {
	ID             string     `json:"id"`
	WorkspaceID    string     `json:"workspace_id"`
	OrganiserID    string     `json:"organiser_id"`
	Title          string     `json:"title"`
	StartsAt       time.Time  `json:"starts_at"`
	EndsAt         time.Time  `json:"ends_at"`
	Timezone       string     `json:"timezone"`
	Repeats        string     `json:"repeats" enum:"none,daily,weekly,monthly"`
	RepeatUntil    *time.Time `json:"repeat_until,omitempty" jsonschema:"When the series ends; no date starts after it. Absent while it repeats for good."`
	SeriesID       string     `json:"series_id,omitempty" jsonschema:"The series this meeting is one changed occurrence of."`
	VoiceChannelID string     `json:"voice_channel_id,omitempty"`
	Link           string     `json:"link,omitempty"`
	CancelledAt    *time.Time `json:"cancelled_at,omitempty"`
}

func refOf(m *Meeting) MeetingRef {
	return MeetingRef{
		ID: m.ID, WorkspaceID: m.WorkspaceID, OrganiserID: m.OrganiserID, Title: m.Title, StartsAt: m.StartsAt,
		EndsAt: m.EndsAt, Timezone: m.Timezone, Repeats: string(m.Repeats), RepeatUntil: m.RepeatUntil, SeriesID: m.SeriesID,
		VoiceChannelID: m.VoiceChannelID, Link: m.Link, CancelledAt: m.CancelledAt,
	}
}

// MeetingEvent is the payload for a meeting created, changed, cancelled or restored.
type MeetingEvent struct {
	Meeting MeetingRef `json:"meeting"`
	ActorID string     `json:"actor_id"`
	// UserIDs is everyone whose calendar shows the change, people just uninvited included.
	UserIDs []string `json:"user_ids"`
	// InvitedIDs is who the change invited for the first time.
	InvitedIDs []string `json:"invited_ids"`
	// UninvitedIDs is who the change took off the meeting; UserIDs holds them too.
	UninvitedIDs []string `json:"uninvited_ids,omitempty"`
	Moved        *Move    `json:"moved,omitempty" jsonschema:"Set when the change moved a meeting that is on."`
	BookedBy     string   `json:"booked_by,omitempty" jsonschema:"The visitor's name when they booked, moved or cancelled this call on a booking page."`
	// SameCall is unset by an older server, whose events then mail the visitor as they did.
	SameCall bool `json:"same_call,omitempty" jsonschema:"Set when the change left the meeting's times, link and whether it is on as they were."`
}

// Move is the first date ahead a change moved, as it is now and as it was; a series' later dates moved with it.
type Move struct {
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
	WasStartsAt time.Time `json:"was_starts_at"`
	WasEndsAt   time.Time `json:"was_ends_at"`
	NewTimezone bool      `json:"new_timezone,omitempty" jsonschema:"Set when the series repeats in another time zone now, so later dates may have moved by another amount or not at all."`
}

// ReplyEvent is the payload for meeting.replied.
type ReplyEvent struct {
	MeetingID   string   `json:"meeting_id"`
	WorkspaceID string   `json:"workspace_id"`
	ActorID     string   `json:"actor_id"`
	Reply       string   `json:"reply" enum:"accepted,declined"`
	UserIDs     []string `json:"user_ids"`
}

// CallNotesEvent is the payload for meeting.call_notes_saved; it never carries the notes, which only the meeting's
// people read.
type CallNotesEvent struct {
	Meeting MeetingRef `json:"meeting"`
	ActorID string     `json:"actor_id"`
	UserIDs []string   `json:"user_ids"`
	Cleared bool       `json:"cleared,omitempty" jsonschema:"Set when the save left the meeting with no call notes."`
}

// ReminderEvent is the payload for meeting.reminder_due: one occurrence is about to start for UserIDs.
type ReminderEvent struct {
	Meeting  MeetingRef `json:"meeting"`
	StartsAt time.Time  `json:"occurrence_starts_at" jsonschema:"When this occurrence starts."`
	UserIDs  []string   `json:"user_ids"`
}

// DueDateReminderEvent is the payload for due_date.reminder_due: a ticket is due tomorrow, or today, for its developer.
type DueDateReminderEvent struct {
	TicketID    string   `json:"ticket_id"`
	ProjectID   string   `json:"project_id"`
	WorkspaceID string   `json:"workspace_id"`
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	DueOn       string   `json:"due_on" jsonschema:"The due date as YYYY-MM-DD."`
	UserIDs     []string `json:"user_ids"`
}

func outboxEvent(topic string, payload any) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: payload}
}
