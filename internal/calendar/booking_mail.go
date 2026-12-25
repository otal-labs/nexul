package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// ErrMailOff is a Mailer's answer when the instance has no email connector, so nothing can be sent.
var ErrMailOff = errors.New("email is not set up")

// ErrMailFinal is a Mailer's answer for a mail to not send again: it was refused for good, or taken with no answer.
var ErrMailFinal = errors.New("the mail is not sent again")

// Mail is one email with a calendar invite attached; Method is the invite's iTIP method, REQUEST or CANCEL.
type Mail struct {
	To      string
	Subject string
	Text    string
	Invite  []byte
	Method  string
}

// Mailer sends email through the instance's email connector.
type Mailer interface {
	Send(ctx context.Context, m Mail) error
	// Ready says the instance has an email connector to send through.
	Ready(ctx context.Context) bool
}

// MailReady says booked calls' invites can go out, so a booking page can warn when they can't.
func (s *Service) MailReady(ctx context.Context) bool { return s.mailer.Ready(ctx) }

// HandleBookingMail emails a booked call's visitor whenever the call's meeting is created, moved, given another link, cancelled
// or restored; a meeting no booking made sends nothing.
func (s *Service) HandleBookingMail(ctx context.Context, ev eventbus.Event) error {
	in, err := s.bookingMail(ctx, ev)
	if err != nil || in == nil {
		return err
	}
	return s.sendBookingMail(ctx, in.b.ID, "its visitor", visitorMail(*in))
}

// HandleBookingMemberMail emails the same to the member booked, unless they made the change. It is a consumer of its own:
// a mail to one that is refused, or tried again, neither holds up nor repeats the other's.
func (s *Service) HandleBookingMemberMail(ctx context.Context, ev eventbus.Event) error {
	in, err := s.bookingMail(ctx, ev)
	if err != nil || in == nil || in.p.Email == "" || in.actorID == in.b.UserID {
		return err
	}
	return s.sendBookingMail(ctx, in.b.ID, "its member", memberMail(*in))
}

func (s *Service) sendBookingMail(ctx context.Context, bookingID, whom string, m Mail) error {
	err := s.mailer.Send(ctx, m)
	if errors.Is(err, ErrMailOff) {
		logging.FromCtx(ctx).Info("booking email not sent: the instance has no email connector", "booking_id", bookingID)
		return nil
	}
	if errors.Is(err, ErrMailFinal) {
		logging.FromCtx(ctx).Warn("booking email to "+whom+" failed", "booking_id", bookingID, "err", err)
		return nil
	}
	if err != nil {
		return apperrs.Retryable(fmt.Errorf("email booking %s to %s: %w", bookingID, whom, err))
	}
	return nil
}

// bookingMail reads what a mail about the event's meeting says, nil when no booking made it or the change is nothing the
// visitor has to know, such as the member's own notes.
func (s *Service) bookingMail(ctx context.Context, ev eventbus.Event) (*mailInput, error) {
	var e MeetingEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return nil, apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if e.SameCall {
		return nil, nil
	}
	b, err := s.repo.BookingOfMeeting(ctx, e.Meeting.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m, err := s.repo.Get(ctx, b.MeetingID)
	if err != nil {
		return nil, err
	}
	p, err := s.repo.BookingPage(ctx, b.UserID)
	if err != nil {
		return nil, err
	}
	person, err := s.people.Person(ctx, b.UserID)
	if err != nil {
		return nil, fmt.Errorf("read person %s: %w", b.UserID, err)
	}
	page, err := s.BookingURL(ctx, p.Slug)
	if err != nil {
		return nil, err
	}
	return &mailInput{topic: ev.Topic, actorID: e.ActorID, bookedBy: e.BookedBy, b: b, m: m, p: p, member: person, manage: page + "/manage/" + b.ID + "#" + s.guard.manageToken(b.ID), now: s.now().UTC()}, nil
}

type mailInput struct {
	topic    string
	actorID  string
	bookedBy string
	b        *Booking
	m        *Meeting
	p        *BookingPage
	member   Person
	manage   string
	now      time.Time
}

func (in mailInput) method() string {
	if in.m.Cancelled() {
		return "CANCEL"
	}
	return "REQUEST"
}

// change words what happened to the call, for a subject line.
func (in mailInput) change() string {
	switch {
	case in.m.Cancelled():
		return "is cancelled"
	case in.topic == TopicMeetingCreated:
		return "is booked"
	case in.topic == TopicMeetingRestored:
		return "is back on"
	}
	return "has changed"
}

func visitorMail(in mailInput) Mail {
	subject := "Your call with " + in.member.Name + " " + in.change()
	var t strings.Builder
	fmt.Fprintf(&t, "Hi %s,\n\n%s: %s.\n\n", in.b.Name, subject, when(in.m, in.b.Timezone))
	if !in.m.Cancelled() {
		if in.m.Link != "" {
			fmt.Fprintf(&t, "Join at %s\n\n", in.m.Link)
		}
		if in.m.Link == "" {
			fmt.Fprintf(&t, "%s will send you a link to join.\n\n", in.member.Name)
		}
		fmt.Fprintf(&t, "Need to cancel or pick another time? %s\n", in.manage)
	}
	return Mail{
		To: in.b.Email, Subject: subject, Text: t.String(), Method: in.method(),
		Invite: invite(in, "Call with "+in.member.Name, in.p.Email, in.member.Name, in.manage),
	}
}

func memberMail(in mailInput) Mail {
	who := in.b.Name
	if in.b.Company != "" {
		who += " (" + in.b.Company + ")"
	}
	verb := map[string]string{TopicMeetingCreated: "booked a call", TopicMeetingCancelled: "cancelled their call"}[in.topic]
	if verb == "" {
		verb = "moved their call"
	}
	subject, where := who+" "+verb, " on your booking page"
	// Someone else holding calendar:delete changed it in Nexul, not the visitor.
	if in.bookedBy == "" {
		subject, where = "Your call with "+who+" "+in.change(), " in Nexul"
	}
	var t strings.Builder
	fmt.Fprintf(&t, "%s%s.\n\nWhen: %s\nEmail: %s\n", subject, where, when(in.m, in.p.Timezone), in.b.Email)
	if in.b.Note != "" {
		fmt.Fprintf(&t, "\n%s\n", in.b.Note)
	}
	return Mail{To: in.p.Email, Subject: subject, Text: t.String(), Method: in.method(), Invite: invite(in, in.m.Title, in.p.Email, in.member.Name, "")}
}

// when words a call's time in a timezone, such as Tuesday 8 December 2026, 10:00 to 10:30 (Europe/London).
func when(m *Meeting, timezone string) string {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		loc = time.UTC
	}
	start, end := m.StartsAt.In(loc), m.EndsAt.In(loc)
	return fmt.Sprintf("%s, %s to %s (%s)", start.Format("Monday 2 January 2006"), start.Format("15:04"), end.Format("15:04"), loc.String())
}

// invite is the call as an iCalendar file (RFC 5545) a mail client adds to the calendar; the booking id keeps it
// one event across changes, and the meeting's last change orders them. Only the visitor's copy carries manage.
func invite(in mailInput, summary, organiserEmail, organiserName, manage string) []byte {
	host := "nexul"
	if u, err := url.Parse(in.manage); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	status := "CONFIRMED"
	if in.m.Cancelled() {
		status = "CANCELLED"
	}
	description := in.m.Link
	if !in.m.Cancelled() && manage != "" {
		description = strings.TrimSpace(description + "\n\nCancel or reschedule: " + manage)
	}
	lines := []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Nexul//Booking pages//EN", "CALSCALE:GREGORIAN", "METHOD:" + in.method(),
		"BEGIN:VEVENT",
		"UID:" + in.b.ID + "@" + host,
		"DTSTAMP:" + icsTime(in.now),
		"SEQUENCE:" + strconv.FormatInt(in.m.UpdatedAt.Unix()-in.m.CreatedAt.Unix(), 10),
		"DTSTART:" + icsTime(in.m.StartsAt),
		"DTEND:" + icsTime(in.m.EndsAt),
		"SUMMARY:" + icsText(summary),
		"DESCRIPTION:" + icsText(description),
		"STATUS:" + status,
	}
	if in.m.Link != "" {
		lines = append(lines, "LOCATION:"+icsText(in.m.Link), "URL:"+icsURL(in.m.Link))
	}
	if organiserEmail != "" {
		lines = append(lines, "ORGANIZER;CN="+icsParam(organiserName)+":mailto:"+organiserEmail)
	}
	lines = append(lines,
		"ATTENDEE;CN="+icsParam(in.b.Name)+";ROLE=REQ-PARTICIPANT;PARTSTAT=ACCEPTED:mailto:"+in.b.Email,
		"END:VEVENT", "END:VCALENDAR")
	var out strings.Builder
	for _, l := range lines {
		out.WriteString(icsFold(l))
		out.WriteString("\r\n")
	}
	return []byte(out.String())
}

func icsTime(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// icsText escapes a TEXT value and drops the control characters the format does not allow; a newline becomes \n.
func icsText(v string) string {
	v = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`).Replace(v)
	return strings.Map(func(r rune) rune {
		if (r < 0x20 && r != '\t') || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, v)
}

// icsURL is a URI value with the control characters a link never holds dropped: a line break in it would start a
// property of the writer's choosing, such as an attendee, in everyone's calendar.
func icsURL(v string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, v)
}

// icsParam quotes a parameter value, dropping the characters a quoted one can't hold.
func icsParam(v string) string {
	return `"` + strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(v) + `"`
}

// icsFold splits a content line into lines of at most 75 octets, never inside a UTF-8 character.
func icsFold(line string) string {
	var out strings.Builder
	width := 0
	for _, r := range line {
		n := len(string(r))
		if width+n > 75 {
			out.WriteString("\r\n ")
			width = 1
		}
		out.WriteRune(r)
		width += n
	}
	return out.String()
}
