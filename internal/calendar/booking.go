package calendar

import (
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
)

// Limits on a booking page and what a visitor sends it.
const (
	bookingHorizon     = 30 * 24 * time.Hour
	maxBookingName     = 100
	maxBookingCompany  = 100
	maxBookingNote     = 1000
	maxBookingEmail    = 254
	maxBookingDuration = 4 * 60
	maxBookingBuffer   = 4 * 60
	maxBookingNotice   = 14 * 24 * 60
	maxHoursWindows    = 28
	// bookingsPerDay caps one page's bookings a day, whatever addresses they come from.
	bookingsPerDay = 20
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Window is one stretch of a weekday a booking page takes calls in: Day 0 is Sunday, Start and End are HH:MM in the
// page's timezone.
type Window struct {
	Day   int    `json:"day" jsonschema:"0 Sunday to 6 Saturday."`
	Start string `json:"start" jsonschema:"HH:MM, such as 09:00."`
	End   string `json:"end" jsonschema:"HH:MM after start; 24:00 is midnight."`
}

// BookingPage is a member's public page outside people book a call on; the meetings it makes land in WorkspaceID.
type BookingPage struct {
	UserID          string    `json:"user_id"`
	WorkspaceID     string    `json:"workspace_id"`
	Slug            string    `json:"slug"`
	Enabled         bool      `json:"enabled"`
	Timezone        string    `json:"timezone"`
	Hours           []Window  `json:"hours"`
	DurationMinutes int       `json:"duration_minutes"`
	BufferMinutes   int       `json:"buffer_minutes"`
	NoticeMinutes   int       `json:"notice_minutes"`
	Link            string    `json:"link"`
	Email           string    `json:"email"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Booking is one call a visitor booked on a page; its time and whether it is off are its meeting's.
type Booking struct {
	ID        string
	MeetingID string
	UserID    string
	Name      string
	Company   string
	Email     string
	Note      string
	Timezone  string
	CreatedAt time.Time
}

// BookingPatch changes a booking page; nil keeps a field.
type BookingPatch struct {
	WorkspaceID     *string
	Slug            *string
	Enabled         *bool
	Timezone        *string
	Hours           *[]Window
	DurationMinutes *int
	BufferMinutes   *int
	NoticeMinutes   *int
	Link            *string
	Email           *string
}

// BookingRequest is what a visitor sends to book a slot.
type BookingRequest struct {
	StartsAt time.Time
	Name     string
	Company  string
	Email    string
	Note     string
	Timezone string
	// Website is a field people never see; a form that fills it was filled by a script.
	Website   string
	Challenge string
	Nonce     string
	// Turnstile is the token the form's bot check gave, when the instance has one.
	Turnstile string
}

func (p BookingPatch) apply(b *BookingPage) {
	setIf(&b.WorkspaceID, p.WorkspaceID)
	setIf(&b.Slug, p.Slug)
	setIf(&b.Enabled, p.Enabled)
	setIf(&b.Timezone, p.Timezone)
	setIf(&b.Hours, p.Hours)
	setIf(&b.DurationMinutes, p.DurationMinutes)
	setIf(&b.BufferMinutes, p.BufferMinutes)
	setIf(&b.NoticeMinutes, p.NoticeMinutes)
	setIf(&b.Link, p.Link)
	setIf(&b.Email, p.Email)
}

// defaultHours are weekdays nine to five.
func defaultHours() []Window {
	out := make([]Window, 0, 5)
	for day := 1; day <= 5; day++ {
		out = append(out, Window{Day: day, Start: "09:00", End: "17:00"})
	}
	return out
}

func (b *BookingPage) normalize() {
	b.WorkspaceID = strings.TrimSpace(b.WorkspaceID)
	b.Slug = strings.ToLower(strings.TrimSpace(b.Slug))
	b.Timezone = strings.TrimSpace(b.Timezone)
	b.Link = strings.TrimSpace(b.Link)
	b.Email = strings.TrimSpace(b.Email)
	if b.Timezone == "" {
		b.Timezone = "UTC"
	}
	slices.SortFunc(b.Hours, func(a, c Window) int {
		if a.Day != c.Day {
			return a.Day - c.Day
		}
		return strings.Compare(a.Start, c.Start)
	})
}

func (b *BookingPage) validate() error {
	if len(b.Slug) < 3 || len(b.Slug) > 40 || !slugPattern.MatchString(b.Slug) {
		return fmt.Errorf("%w: a booking page's address is 3 to 40 lowercase letters, digits and single dashes, such as alice-smith", apperrs.ErrInvalid)
	}
	if _, err := time.LoadLocation(b.Timezone); err != nil {
		return fmt.Errorf("%w: timezone %q is not an IANA timezone such as Europe/London", apperrs.ErrInvalid, b.Timezone)
	}
	if err := b.validateMinutes(); err != nil {
		return err
	}
	if err := validLink(b.Link); err != nil {
		return err
	}
	if b.Email != "" && !validEmail(b.Email) {
		return fmt.Errorf("%w: email %q is not an address such as alice@example.com", apperrs.ErrInvalid, b.Email)
	}
	if b.Enabled && b.WorkspaceID == "" {
		return fmt.Errorf("%w: a booking page needs a workspace for its calls before it is on; workspace_list lists yours", apperrs.ErrInvalid)
	}
	return validHours(b.Hours)
}

func (b *BookingPage) validateMinutes() error {
	if b.DurationMinutes < 5 || b.DurationMinutes > maxBookingDuration {
		return fmt.Errorf("%w: a call lasts 5 to %d minutes", apperrs.ErrInvalid, maxBookingDuration)
	}
	if b.BufferMinutes < 0 || b.BufferMinutes > maxBookingBuffer {
		return fmt.Errorf("%w: the buffer is 0 to %d minutes", apperrs.ErrInvalid, maxBookingBuffer)
	}
	if b.NoticeMinutes < 0 || b.NoticeMinutes > maxBookingNotice {
		return fmt.Errorf("%w: the notice is 0 to %d minutes", apperrs.ErrInvalid, maxBookingNotice)
	}
	return nil
}

func validHours(hours []Window) error {
	if len(hours) > maxHoursWindows {
		return fmt.Errorf("%w: a booking page has at most %d stretches of hours", apperrs.ErrInvalid, maxHoursWindows)
	}
	for i, w := range hours {
		start, okStart := clockMinutes(w.Start)
		end, okEnd := clockMinutes(w.End)
		if w.Day < 0 || w.Day > 6 || !okStart || !okEnd || end <= start {
			return fmt.Errorf("%w: hours are a day 0 (Sunday) to 6 with a start before its end as HH:MM, such as {day 1, 09:00, 17:00}", apperrs.ErrInvalid)
		}
		if i > 0 && hours[i-1].Day == w.Day {
			prevEnd, _ := clockMinutes(hours[i-1].End)
			if start < prevEnd {
				return fmt.Errorf("%w: two stretches of hours on day %d overlap", apperrs.ErrInvalid, w.Day)
			}
		}
	}
	return nil
}

// clockMinutes reads HH:MM, 24:00 included, as minutes after midnight.
func clockMinutes(v string) (int, bool) {
	var h, m int
	if len(v) != 5 || v[2] != ':' {
		return 0, false
	}
	if _, err := fmt.Sscanf(v, "%02d:%02d", &h, &m); err != nil {
		return 0, false
	}
	if h < 0 || m < 0 || m > 59 || h > 24 || (h == 24 && m != 0) {
		return 0, false
	}
	return h*60 + m, true
}

func validEmail(v string) bool {
	a, err := mail.ParseAddress(v)
	return err == nil && a.Address == v && len(v) <= maxBookingEmail
}

func (r *BookingRequest) normalize() {
	r.Name = strings.TrimSpace(r.Name)
	r.Company = strings.TrimSpace(r.Company)
	r.Email = strings.TrimSpace(r.Email)
	r.Note = strings.TrimSpace(r.Note)
	r.Timezone = strings.TrimSpace(r.Timezone)
	r.StartsAt = r.StartsAt.UTC()
	if _, err := time.LoadLocation(r.Timezone); err != nil || r.Timezone == "" {
		r.Timezone = "UTC"
	}
}

func (r *BookingRequest) validate() error {
	if r.Name == "" || len([]rune(r.Name)) > maxBookingName {
		return fmt.Errorf("%w: give your name, at most %d characters", apperrs.ErrInvalid, maxBookingName)
	}
	if len([]rune(r.Company)) > maxBookingCompany {
		return fmt.Errorf("%w: a company is at most %d characters", apperrs.ErrInvalid, maxBookingCompany)
	}
	if !validEmail(r.Email) {
		return fmt.Errorf("%w: give an email address such as alice@example.com", apperrs.ErrInvalid)
	}
	if len([]rune(r.Note)) > maxBookingNote {
		return fmt.Errorf("%w: a note is at most %d characters", apperrs.ErrInvalid, maxBookingNote)
	}
	if strings.ContainsAny(r.Name+r.Company, fence.LineBreaks) {
		return fmt.Errorf("%w: a name and company are one line each", apperrs.ErrInvalid)
	}
	// A visitor is anyone, and the name lands in a member's calendar title: text nobody can see, such as a direction
	// override, would make it read as something else.
	for _, v := range []string{r.Name, r.Company, strings.ReplaceAll(r.Note, "\r", "")} {
		if !utf8.ValidString(v) || strings.ContainsFunc(v, fence.Hidden) {
			return fmt.Errorf("%w: the form holds characters that cannot be seen; remove them and try again", apperrs.ErrInvalid)
		}
	}
	return nil
}

// callLength is how long a call booked on p lasts.
func (b *BookingPage) callLength() time.Duration {
	return time.Duration(b.DurationMinutes) * time.Minute
}

// Slots are the starts a visitor may book on p between from and to for a call of length, in order: inside its hours, after
// its notice, and clear of busy, each busy time widened by the buffer on both sides.
func (b *BookingPage) Slots(now, from, to time.Time, length time.Duration, busy []Occurrence) []time.Time {
	loc, err := time.LoadLocation(b.Timezone)
	if err != nil {
		loc = time.UTC
	}
	buffer := time.Duration(b.BufferMinutes) * time.Minute
	earliest := now.Add(time.Duration(b.NoticeMinutes) * time.Minute)
	if from.Before(earliest) {
		from = earliest
	}
	var out []time.Time
	// Walked at noon, which every day has: where clocks go forward at midnight, one has no midnight.
	day := time.Date(from.In(loc).Year(), from.In(loc).Month(), from.In(loc).Day(), 12, 0, 0, 0, loc)
	for ; day.Before(to.AddDate(0, 0, 1)); day = day.AddDate(0, 0, 1) {
		for _, w := range b.Hours {
			if int(day.Weekday()) != w.Day {
				continue
			}
			startMin, _ := clockMinutes(w.Start)
			endMin, _ := clockMinutes(w.End)
			end := time.Date(day.Year(), day.Month(), day.Day(), 0, endMin, 0, 0, loc)
			for s := time.Date(day.Year(), day.Month(), day.Day(), 0, startMin, 0, 0, loc); !s.Add(length).After(end); s = s.Add(b.callLength()) {
				if s.Before(from) || !s.Before(to) || overlapsBusy(s, s.Add(length), buffer, busy) {
					continue
				}
				out = append(out, s.UTC())
			}
		}
	}
	return out
}

func overlapsBusy(start, end time.Time, buffer time.Duration, busy []Occurrence) bool {
	return slices.ContainsFunc(busy, func(o Occurrence) bool {
		return start.Before(o.EndsAt.Add(buffer)) && end.After(o.StartsAt.Add(-buffer))
	})
}
