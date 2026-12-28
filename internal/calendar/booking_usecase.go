package calendar

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Person is what a booking page shows of its member.
type Person struct {
	Name     string
	Login    string
	Timezone string
}

// People reads the member a booking page belongs to.
type People interface {
	Person(ctx context.Context, userID string) (Person, error)
}

// PublicBookingPage is what a visitor sees: who they book, how long a call is, and the free slots.
type PublicBookingPage struct {
	Slug            string      `json:"slug"`
	Name            string      `json:"name"`
	Timezone        string      `json:"timezone"`
	DurationMinutes int         `json:"duration_minutes"`
	Slots           []time.Time `json:"slots"`
	Challenge       Challenge   `json:"challenge"`
	// EmailInvites says a booking emails the visitor an invite, so the page never promises one that won't come.
	EmailInvites bool `json:"email_invites"`
	// TurnstileSiteKey is the bot check the form shows before it sends, empty when the instance has none.
	TurnstileSiteKey string `json:"turnstile_site_key,omitempty"`
}

// BookingView is one booking as its cancel and reschedule link shows it.
type BookingView struct {
	ID              string      `json:"id"`
	Slug            string      `json:"slug"`
	Name            string      `json:"name"`
	VisitorName     string      `json:"visitor_name"`
	StartsAt        time.Time   `json:"starts_at"`
	EndsAt          time.Time   `json:"ends_at"`
	Timezone        string      `json:"timezone"`
	DurationMinutes int         `json:"duration_minutes"`
	Link            string      `json:"link,omitempty"`
	Cancelled       bool        `json:"cancelled"`
	Slots           []time.Time `json:"slots"`
}

// BookingReceipt is what a visitor gets back for a booking: its time and the token of its cancel and reschedule link.
type BookingReceipt struct {
	ID       string    `json:"id"`
	Token    string    `json:"token"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Link     string    `json:"link,omitempty"`
}

// MyBookingPage returns the caller's booking page, or the one they would start from, switched off, when they have none
// or when someone is viewing as them.
func (s *Service) MyBookingPage(ctx context.Context) (*BookingPage, error) {
	actor := actorID(ctx)
	if actor == "" {
		return nil, fmt.Errorf("%w: a booking page belongs to a person", apperrs.ErrUnauthorized)
	}
	if identity.InView(ctx) {
		return s.defaultPage(ctx, actor)
	}
	p, err := s.repo.BookingPage(ctx, actor)
	if errors.Is(err, apperrs.ErrNotFound) {
		p, err = s.defaultPage(ctx, actor)
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) defaultPage(ctx context.Context, userID string) (*BookingPage, error) {
	person, err := s.people.Person(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("read person %s: %w", userID, err)
	}
	return &BookingPage{
		UserID: userID, Slug: slugOf(person.Login), Timezone: cmp.Or(person.Timezone, "UTC"), Hours: defaultHours(),
		DurationMinutes: 30, NoticeMinutes: 240,
	}, nil
}

// slugOf turns a login into a booking page address, padded when it is too short to be one.
func slugOf(login string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(login) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > 32 {
		slug = strings.Trim(slug[:32], "-")
	}
	if len(slug) < 3 {
		slug = strings.Trim(slug+"-calls", "-")
	}
	return slug
}

// UpdateBookingPage changes the caller's booking page; having it on, or moving it, needs calendar:write in its workspace,
// where its calls land. Whoever lost that can still switch it off.
func (s *Service) UpdateBookingPage(ctx context.Context, patch BookingPatch) (*BookingPage, error) {
	defer s.changingPages.Take(actorID(ctx))()
	p, err := s.MyBookingPage(ctx)
	if err != nil {
		return nil, err
	}
	was := p.WorkspaceID
	patch.apply(p)
	p.normalize()
	if err := p.validate(); err != nil {
		return nil, err
	}
	if p.WorkspaceID != "" && (p.Enabled || p.WorkspaceID != was) {
		if err := s.gate.Require(ctx, p.WorkspaceID, permissions.CalendarWrite); err != nil {
			return nil, err
		}
	}
	now := s.now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	err = s.repo.SaveBookingPage(ctx, p, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicBookingPageChanged, Payload: BookingPageChangedEvent{UserID: p.UserID}})
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, fmt.Errorf("%w: the address %s is taken; pick another slug", apperrs.ErrConflict, p.Slug)
	}
	if err != nil {
		return nil, fmt.Errorf("save booking page: %w", err)
	}
	return p, nil
}

// BookingURL is the page's public address on this instance.
func (s *Service) BookingURL(ctx context.Context, slug string) (string, error) {
	base, err := s.instanceURL(ctx)
	if err != nil {
		return "", fmt.Errorf("read instance url: %w", err)
	}
	return strings.TrimRight(base, "/") + "/book/" + slug, nil
}

// PublicBookingPage is the page at slug as a visitor sees it, with a fresh challenge for the booking form.
func (s *Service) PublicBookingPage(ctx context.Context, slug string) (*PublicBookingPage, error) {
	p, err := s.openPage(ctx, slug)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	slots, err := s.freeSlots(ctx, p, now, nil)
	if err != nil {
		return nil, err
	}
	person, err := s.people.Person(ctx, p.UserID)
	if err != nil {
		return nil, fmt.Errorf("read person %s: %w", p.UserID, err)
	}
	challenge, err := s.guard.challenge(now)
	if err != nil {
		return nil, err
	}
	return &PublicBookingPage{
		Slug: p.Slug, Name: person.Name, Timezone: p.Timezone, DurationMinutes: p.DurationMinutes,
		Slots: slots, Challenge: challenge, EmailInvites: s.MailReady(ctx), TurnstileSiteKey: s.bots.SiteKey(ctx),
	}, nil
}

// openPage is the switched-on page at slug whose member still belongs to its workspace; any other is not found.
func (s *Service) openPage(ctx context.Context, slug string) (*BookingPage, error) {
	p, err := s.repo.BookingPageBySlug(ctx, strings.ToLower(strings.TrimSpace(slug)))
	if err != nil {
		return nil, err
	}
	if !p.Enabled {
		return nil, fmt.Errorf("booking page %s: %w", slug, apperrs.ErrNotFound)
	}
	members, err := s.members.ListMemberUserIDs(ctx, p.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members of workspace %s: %w", p.WorkspaceID, err)
	}
	if !slices.Contains(members, p.UserID) {
		return nil, fmt.Errorf("booking page %s: %w", slug, apperrs.ErrNotFound)
	}
	return p, nil
}

// freeSlots are p's bookable starts over the next 30 days. For a call already booked, moving, they are those its own length
// fits, which p may have changed since, and it takes no time itself; nil is a new call.
func (s *Service) freeSlots(ctx context.Context, p *BookingPage, now time.Time, moving *Meeting) ([]time.Time, error) {
	length := p.callLength()
	if moving != nil {
		length = moving.EndsAt.Sub(moving.StartsAt)
	}
	to := now.Add(bookingHorizon)
	// A meeting just over, or one after the last start, still holds its buffer.
	buffer := time.Duration(p.BufferMinutes) * time.Minute
	from, until := now.Add(-buffer), to.Add(length+buffer)
	ms, err := s.repo.Busy(ctx, p.UserID, RangeFilter{From: from, To: until})
	if err != nil {
		return nil, err
	}
	ms = slices.DeleteFunc(ms, func(m *Meeting) bool { return moving != nil && m.ID == moving.ID })
	byMeeting, err := s.Expand(ctx, ms, from, until)
	if err != nil {
		return nil, err
	}
	var busy []Occurrence
	for _, m := range ms {
		busy = append(busy, byMeeting[m.ID]...)
	}
	return p.Slots(now, now, to, length, busy), nil
}

// Book books a free slot on the page at slug for a visitor at addr: it puts a meeting on the member's calendar,
// which tells them, and the invites go out by email from the meeting's event.
func (s *Service) Book(ctx context.Context, slug, addr string, req BookingRequest) (*BookingReceipt, error) {
	now := s.now().UTC()
	if req.Website != "" {
		return nil, fmt.Errorf("%w: the form's check failed; reload the page and try again", apperrs.ErrInvalid)
	}
	req.normalize()
	if err := req.validate(); err != nil {
		return nil, err
	}
	if err := s.guard.spend(now, req.Challenge, req.Nonce); err != nil {
		return nil, err
	}
	if err := s.guard.take(now, httpx.LimitKey(addr)); err != nil {
		return nil, err
	}
	if err := s.bots.Verify(ctx, req.Turnstile); err != nil {
		return nil, err
	}
	p, err := s.openPage(ctx, slug)
	if err != nil {
		return nil, err
	}
	defer s.changingPages.Take(p.UserID)()
	booked, err := s.repo.CountBookingsSince(ctx, p.UserID, now.Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	if booked >= bookingsPerDay {
		return nil, fmt.Errorf("%w: this page takes no more bookings today; try again tomorrow", apperrs.ErrRateLimited)
	}
	if err := s.requireFree(ctx, p, now, req.StartsAt, nil); err != nil {
		return nil, err
	}
	m := bookedMeeting(p, req, now)
	b := &Booking{
		ID: ids.New(), MeetingID: m.ID, UserID: p.UserID, Name: req.Name, Company: req.Company, Email: req.Email,
		Note: req.Note, Timezone: req.Timezone, CreatedAt: now,
	}
	ev := MeetingEvent{Meeting: refOf(m), UserIDs: []string{p.UserID}, BookedBy: req.Name}
	if err := s.repo.SaveBooking(ctx, m, b, outboxEvent(TopicMeetingCreated, ev)); err != nil {
		return nil, fmt.Errorf("book a call on %s: %w", p.Slug, err)
	}
	return &BookingReceipt{ID: b.ID, Token: s.guard.manageToken(b.ID), StartsAt: m.StartsAt, EndsAt: m.EndsAt, Link: m.Link}, nil
}

// requireFree refuses a start that is not one of p's free slots now; a caller holds the page's turn until it has saved, or two
// visitors both get the slot.
func (s *Service) requireFree(ctx context.Context, p *BookingPage, now, start time.Time, moving *Meeting) error {
	slots, err := s.freeSlots(ctx, p, now, moving)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(slots, start.Equal) {
		return fmt.Errorf("%w: that time is no longer free; pick another", apperrs.ErrConflict)
	}
	return nil
}

// bookedMeeting is the meeting a booking puts on the member's calendar, organised by them.
func bookedMeeting(p *BookingPage, req BookingRequest, now time.Time) *Meeting {
	who := req.Name
	if req.Company != "" {
		who += " (" + req.Company + ")"
	}
	title := []rune("Call with " + who)
	if len(title) > maxTitle {
		title = title[:maxTitle]
	}
	notes := "Booked on your booking page by " + who + ", " + req.Email + "."
	if req.Note != "" {
		notes += "\n\n" + req.Note
	}
	m := &Meeting{
		ID: ids.New(), WorkspaceID: p.WorkspaceID, OrganiserID: p.UserID, Title: string(title), Notes: notes,
		StartsAt: req.StartsAt, EndsAt: req.StartsAt.Add(time.Duration(p.DurationMinutes) * time.Minute),
		Timezone: p.Timezone, Link: p.Link, Repeats: RepeatNone, RemindMinutes: DefaultRemind, Invitees: []Invitee{},
		CreatedAt: now, UpdatedAt: now,
	}
	m.normalize()
	m.planReminder(now, nil)
	return m
}

// ViewBooking is the booking id's cancel and reschedule link, with the slots it may move to.
func (s *Service) ViewBooking(ctx context.Context, id, token string) (*BookingView, error) {
	b, m, p, err := s.managed(ctx, id, token)
	if err != nil {
		return nil, err
	}
	return s.bookingView(ctx, b, m, p)
}

// CancelBooking cancels a booking from its link; the meeting stays on the member's calendar, cancelled.
func (s *Service) CancelBooking(ctx context.Context, id, token string) (*BookingView, error) {
	b, m, p, err := s.managed(ctx, id, token)
	if err != nil {
		return nil, err
	}
	if m.Cancelled() {
		return s.bookingView(ctx, b, m, p)
	}
	now := s.now().UTC()
	if err := notOver(m, now); err != nil {
		return nil, err
	}
	err = s.repo.Change(ctx, m.ID, func(stored *Meeting, _ []*Meeting) (Changed, error) {
		m = stored
		if m.Cancelled() {
			return Changed{}, nil
		}
		if err := notOver(m, now); err != nil {
			return Changed{}, err
		}
		applyCancel(m, new(true), now)
		return bookingChanged(b, m, m, TopicMeetingCancelled, now), nil
	})
	if err != nil {
		return nil, fmt.Errorf("cancel booking %s: %w", b.ID, err)
	}
	return s.bookingView(ctx, b, m, p)
}

// RescheduleBooking moves a booking to another free slot from its link.
func (s *Service) RescheduleBooking(ctx context.Context, id, token string, start time.Time) (*BookingView, error) {
	b, m, p, err := s.managed(ctx, id, token)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	if err := movable(m, now); err != nil {
		return nil, err
	}
	_, err = s.openPage(ctx, p.Slug)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("reschedule booking %s: %w", id, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: this booking page is off, so the call can't move; cancel it instead", apperrs.ErrConflict)
	}
	start = start.UTC()
	defer s.changingPages.Take(p.UserID)()
	if err := s.requireFree(ctx, p, now, start, m); err != nil {
		return nil, err
	}
	err = s.repo.Change(ctx, m.ID, func(stored *Meeting, _ []*Meeting) (Changed, error) {
		m = stored
		if err := movable(m, now); err != nil {
			return Changed{}, err
		}
		before := m.clone()
		m.EndsAt, m.StartsAt = start.Add(m.EndsAt.Sub(m.StartsAt)), start
		return bookingChanged(b, before, m, TopicMeetingUpdated, now), nil
	})
	if err != nil {
		return nil, fmt.Errorf("move booking %s: %w", b.ID, err)
	}
	return s.bookingView(ctx, b, m, p)
}

// notOver refuses to cancel a call that has happened: both sides would be mailed that it is off.
func notOver(m *Meeting, now time.Time) error {
	if !m.EndsAt.After(now) {
		return fmt.Errorf("%w: this call is over", apperrs.ErrConflict)
	}
	return nil
}

// movable refuses to move a call that is cancelled or has started.
func movable(m *Meeting, now time.Time) error {
	if m.Cancelled() {
		return fmt.Errorf("%w: this call is cancelled; book a new one instead", apperrs.ErrConflict)
	}
	if !m.StartsAt.After(now) {
		return fmt.Errorf("%w: this call has already started", apperrs.ErrConflict)
	}
	return nil
}

func bookingChanged(b *Booking, before, m *Meeting, topic string, now time.Time) Changed {
	m.UpdatedAt = now
	m.planReminder(now, nil)
	return Changed{Meetings: []*Meeting{m}, Events: []eventbus.OutboxEvent{outboxEvent(topic, MeetingEvent{Meeting: refOf(m), UserIDs: m.Audience(), BookedBy: b.Name, Moved: moveOf(before, m, now, nil)})}}
}

// managed reads a booking whose link token is right, with its meeting and page; a wrong token finds nothing.
func (s *Service) managed(ctx context.Context, id, token string) (*Booking, *Meeting, *BookingPage, error) {
	if err := s.guard.checkManage(id, token); err != nil {
		return nil, nil, nil, err
	}
	b, err := s.repo.Booking(ctx, id)
	if err != nil {
		return nil, nil, nil, err
	}
	m, err := s.repo.Get(ctx, b.MeetingID)
	if err != nil {
		return nil, nil, nil, err
	}
	p, err := s.repo.BookingPage(ctx, b.UserID)
	if err != nil {
		return nil, nil, nil, err
	}
	return b, m, p, nil
}

func (s *Service) bookingView(ctx context.Context, b *Booking, m *Meeting, p *BookingPage) (*BookingView, error) {
	person, err := s.people.Person(ctx, b.UserID)
	if err != nil {
		return nil, fmt.Errorf("read person %s: %w", b.UserID, err)
	}
	v := &BookingView{
		ID: b.ID, Slug: p.Slug, Name: person.Name, VisitorName: b.Name, StartsAt: m.StartsAt, EndsAt: m.EndsAt,
		Timezone: p.Timezone, DurationMinutes: int(m.EndsAt.Sub(m.StartsAt).Minutes()), Link: m.Link, Cancelled: m.Cancelled(),
	}
	now := s.now().UTC()
	if v.Cancelled || !m.StartsAt.After(now) {
		return v, nil
	}
	_, err = s.openPage(ctx, p.Slug)
	if errors.Is(err, apperrs.ErrNotFound) {
		return v, nil
	}
	if err != nil {
		return nil, err
	}
	if v.Slots, err = s.freeSlots(ctx, p, now, m); err != nil {
		return nil, err
	}
	return v, nil
}
