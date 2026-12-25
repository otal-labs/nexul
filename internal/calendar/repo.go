package calendar

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Repo stores meetings with their invitees; every write carries its events for the outbox.
type Repo interface {
	ReminderRepo
	BookingRepo
	// Get returns one meeting with its invitees, or ErrNotFound.
	Get(ctx context.Context, id string) (*Meeting, error)
	// ListVisible returns the meetings in a workspace userID organises or is invited to that may take place in the
	// range, each with its invitees.
	ListVisible(ctx context.Context, workspaceID, userID string, f RangeFilter) ([]*Meeting, error)
	// PageVisible reads one window of those meetings, by start then id, and how many there are.
	PageVisible(ctx context.Context, workspaceID, userID string, f RangeFilter, w paging.Window) ([]*Meeting, int, error)
	// Replacements returns the meetings standing in for occurrences of the given series.
	Replacements(ctx context.Context, seriesIDs []string) ([]*Meeting, error)
	// Save inserts or updates each meeting with its invitees, keeping a reply already stored, in one transaction. A new
	// meeting standing in for an occurrence another one already stands in for is ErrConflict.
	Save(ctx context.Context, meetings []*Meeting, evts ...eventbus.OutboxEvent) error
	// Change reads meeting id, with every meeting standing in for one of its occurrences, and stores what change makes of
	// them, all in one transaction: whatever someone else saved since the caller read them is what change starts from.
	// Its error stores nothing. ErrNotFound for a meeting that is gone.
	Change(ctx context.Context, id string, change MeetingChange) error
	// FindVisible returns up to limit meetings in a workspace userID organises or is invited to whose title or call
	// notes hold every one of words, lowercase, most recently changed first.
	FindVisible(ctx context.Context, workspaceID, userID string, words []string, limit int) ([]*Meeting, error)
}

// MeetingChange turns a meeting as stored into what to store.
type MeetingChange func(m *Meeting, replacements []*Meeting) (Changed, error)

// Changed is what one change stores: meetings as Save does, then call notes, a reply, and its events. A checked write whose
// meeting's notes were saved after its Base is ErrConflict, one whose meeting is gone ErrNotFound.
type Changed struct {
	Meetings []*Meeting
	Notes    []NotesWrite
	Reply    *ReplyWrite
	Events   []eventbus.OutboxEvent
}

// ReplyWrite is one invitee's reply to store on each of several meetings.
type ReplyWrite struct {
	MeetingIDs []string
	UserID     string
	Reply      Reply
	At         time.Time
}

// NotesWrite is one meeting's call notes to store; Checked stores them only when the ones stored were saved at Base,
// nil meaning none were.
type NotesWrite struct {
	Meeting *Meeting
	Base    *time.Time
	Checked bool
}

// ReminderRepo is what the reminder loop reads and marks.
type ReminderRepo interface {
	// NextReminder is the earliest reminder any meeting has planned; ok is false when none has one.
	NextReminder(ctx context.Context) (at time.Time, ok bool, err error)
	// RemindersDue returns the meetings whose planned reminder is at or before now, with their invitees.
	RemindersDue(ctx context.Context, now time.Time) ([]*Meeting, error)
	// MarkReminded moves a meeting's planned reminder on from the one it sent, with the reminder's event; a meeting
	// changed meanwhile, whose plan is no longer sent, is left alone and sends nothing.
	MarkReminded(ctx context.Context, m *Meeting, sent time.Time, evts ...eventbus.OutboxEvent) error
	// DueTickets returns the tickets due on a date in [fromDate, toDate] whose developer has not been reminded of
	// that date, leaving out a ticket in a done column or with no developer.
	DueTickets(ctx context.Context, fromDate, toDate string) ([]DueTicket, error)
	// MarkTicketReminded records that the ticket's developer heard of dueOn, with the reminder's event.
	MarkTicketReminded(ctx context.Context, ticketID, dueOn string, at time.Time, evts ...eventbus.OutboxEvent) error
}

// BookingRepo stores booking pages and the bookings made on them.
type BookingRepo interface {
	// BookingPage returns a member's page, or ErrNotFound.
	BookingPage(ctx context.Context, userID string) (*BookingPage, error)
	// BookingPageBySlug returns the page at an address, or ErrNotFound.
	BookingPageBySlug(ctx context.Context, slug string) (*BookingPage, error)
	// SaveBookingPage inserts or updates a page; ErrConflict when another page holds its slug.
	SaveBookingPage(ctx context.Context, p *BookingPage, evts ...eventbus.OutboxEvent) error
	// Busy returns the meetings in any workspace userID organises or has not declined that may fall in the range,
	// leaving out cancelled ones.
	Busy(ctx context.Context, userID string, f RangeFilter) ([]*Meeting, error)
	// Booking returns one booking, or ErrNotFound.
	Booking(ctx context.Context, id string) (*Booking, error)
	// BookingOfMeeting returns the booking that made a meeting, or ErrNotFound.
	BookingOfMeeting(ctx context.Context, meetingID string) (*Booking, error)
	// SaveBooking stores a new booking with the meeting it made, in one transaction.
	SaveBooking(ctx context.Context, m *Meeting, b *Booking, evts ...eventbus.OutboxEvent) error
	// CountBookingsSince counts a page's bookings made at or after since.
	CountBookingsSince(ctx context.Context, userID string, since time.Time) (int, error)
}
