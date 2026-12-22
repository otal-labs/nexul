package calendar

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var fixedNow = at("2026-11-01T08:00:00Z")

// fakeRepo is an in-memory Repo that keeps every event it was handed.
type fakeRepo struct {
	mu        sync.Mutex
	meetings  map[string]*Meeting
	events    []eventbus.OutboxEvent
	due       []DueTicket
	reminded  map[string]string
	saveErr   error
	saveCalls int
	pages     map[string]*BookingPage
	bookings  map[string]*Booking
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{meetings: map[string]*Meeting{}, reminded: map[string]string{}, pages: map[string]*BookingPage{}, bookings: map[string]*Booking{}}
}

func (f *fakeRepo) BookingPage(_ context.Context, userID string) (*BookingPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pages[userID]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	c := *p
	c.Hours = slices.Clone(p.Hours)
	return &c, nil
}

func (f *fakeRepo) BookingPageBySlug(ctx context.Context, slug string) (*BookingPage, error) {
	f.mu.Lock()
	var owner string
	for id, p := range f.pages {
		if p.Slug == slug {
			owner = id
		}
	}
	f.mu.Unlock()
	return f.BookingPage(ctx, owner)
}

func (f *fakeRepo) SaveBookingPage(_ context.Context, p *BookingPage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, other := range f.pages {
		if id != p.UserID && other.Slug == p.Slug {
			return apperrs.ErrConflict
		}
	}
	c := *p
	f.pages[p.UserID] = &c
	return nil
}

func (f *fakeRepo) Busy(_ context.Context, userID string, r RangeFilter) ([]*Meeting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sorted(func(m *Meeting) bool {
		declined := slices.ContainsFunc(m.Invitees, func(i Invitee) bool { return i.UserID == userID && i.Reply == ReplyDeclined })
		return !m.Cancelled() && m.Sees(userID) && !declined && m.StartsAt.Before(r.To) && (m.EndsAt.After(r.From) || m.Repeating())
	}), nil
}

func (f *fakeRepo) Booking(_ context.Context, id string) (*Booking, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.bookings[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	c := *b
	return &c, nil
}

func (f *fakeRepo) BookingOfMeeting(ctx context.Context, meetingID string) (*Booking, error) {
	f.mu.Lock()
	var id string
	for _, b := range f.bookings {
		if b.MeetingID == meetingID {
			id = b.ID
		}
	}
	f.mu.Unlock()
	return f.Booking(ctx, id)
}

func (f *fakeRepo) SaveBooking(ctx context.Context, m *Meeting, b *Booking, evts ...eventbus.OutboxEvent) error {
	if err := f.Save(ctx, []*Meeting{m}, evts...); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := *b
	f.bookings[b.ID] = &c
	return nil
}

func (f *fakeRepo) CountBookingsSince(_ context.Context, userID string, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, b := range f.bookings {
		if b.UserID == userID && !b.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (*Meeting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.meetings[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return m.clone(), nil
}

func (f *fakeRepo) sorted(keep func(*Meeting) bool) []*Meeting {
	var out []*Meeting
	for _, m := range f.meetings {
		if keep(m) {
			out = append(out, m.clone())
		}
	}
	slices.SortFunc(out, func(a, b *Meeting) int {
		if c := a.StartsAt.Compare(b.StartsAt); c != 0 {
			return c
		}
		return compareStrings(a.ID, b.ID)
	})
	return out
}

func compareStrings(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func (f *fakeRepo) ListVisible(_ context.Context, workspaceID, userID string, r RangeFilter) ([]*Meeting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sorted(func(m *Meeting) bool {
		return m.WorkspaceID == workspaceID && m.Sees(userID) && m.StartsAt.Before(r.To) && (m.EndsAt.After(r.From) || m.Repeating())
	}), nil
}

func (f *fakeRepo) PageVisible(_ context.Context, workspaceID, userID string, _ RangeFilter, w paging.Window) ([]*Meeting, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := f.sorted(func(m *Meeting) bool { return m.WorkspaceID == workspaceID && m.Sees(userID) })
	end := min(w.Offset+w.Limit, len(all))
	if w.Offset >= len(all) {
		return []*Meeting{}, len(all), nil
	}
	return all[w.Offset:end], len(all), nil
}

func (f *fakeRepo) Replacements(_ context.Context, seriesIDs []string) ([]*Meeting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sorted(func(m *Meeting) bool { return m.SeriesID != "" && slices.Contains(seriesIDs, m.SeriesID) }), nil
}

func (f *fakeRepo) Save(_ context.Context, ms []*Meeting, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls++
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.takesSlot(ms) {
		return apperrs.ErrConflict
	}
	for _, m := range ms {
		f.meetings[m.ID] = m.clone()
	}
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) SaveOccurrence(_ context.Context, one *Meeting, plan func(series *Meeting, replacements []*Meeting) error, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls++
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.takesSlot([]*Meeting{one}) {
		return apperrs.ErrConflict
	}
	series, standIns := f.meetings[one.SeriesID].clone(), []*Meeting{one}
	for _, m := range f.meetings {
		if m.SeriesID == one.SeriesID {
			standIns = append(standIns, m)
		}
	}
	if err := plan(series, standIns); err != nil {
		return err
	}
	f.meetings[one.ID], f.meetings[series.ID] = one.clone(), series
	f.events = append(f.events, evts...)
	return nil
}

// takesSlot says ms brings a second meeting for an occurrence, as storage checks inside its write.
func (f *fakeRepo) takesSlot(ms []*Meeting) bool {
	return slices.ContainsFunc(ms, func(m *Meeting) bool {
		if _, stored := f.meetings[m.ID]; stored || m.ReplacesAt == nil {
			return false
		}
		for _, other := range f.meetings {
			if other.SeriesID == m.SeriesID && sameTime(other.ReplacesAt, m.ReplacesAt) {
				return true
			}
		}
		return false
	})
}

func (f *fakeRepo) SaveCallNotes(_ context.Context, ms []*Meeting, writes []NotesWrite, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls++
	if f.takesSlot(ms) {
		return apperrs.ErrConflict
	}
	for _, w := range writes {
		stored, ok := f.meetings[w.Meeting.ID]
		if w.Checked && ok && !sameTime(stored.CallNotesAt, w.Base) {
			return apperrs.ErrConflict
		}
		if !ok && !slices.Contains(ms, w.Meeting) {
			return apperrs.ErrNotFound
		}
	}
	for _, m := range ms {
		f.meetings[m.ID] = m.clone()
	}
	for _, w := range writes {
		stored := f.meetings[w.Meeting.ID]
		stored.CallNotes, stored.CallNoteLinks, stored.CallNotesBy, stored.CallNotesAt = w.Meeting.CallNotes, w.Meeting.CallNoteLinks, w.Meeting.CallNotesBy, w.Meeting.CallNotesAt
	}
	f.events = append(f.events, evts...)
	return nil
}

func sameTime(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

func (f *fakeRepo) FindVisible(_ context.Context, workspaceID, userID string, words []string, _ int) ([]*Meeting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sorted(func(m *Meeting) bool {
		if m.WorkspaceID != workspaceID || !m.Sees(userID) {
			return false
		}
		for _, w := range words {
			if !strings.Contains(strings.ToLower(m.Title), w) && !strings.Contains(strings.ToLower(m.CallNotes), w) {
				return false
			}
		}
		return true
	}), nil
}

func (f *fakeRepo) SaveReply(_ context.Context, meetingID, userID string, reply Reply, at time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.meetings[meetingID]
	for i := range m.Invitees {
		if m.Invitees[i].UserID == userID {
			m.Invitees[i].Reply, m.Invitees[i].RepliedAt = reply, &at
			f.events = append(f.events, evts...)
			return nil
		}
	}
	return apperrs.ErrNotFound
}

func (f *fakeRepo) NextReminder(context.Context) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var next *time.Time
	for _, m := range f.meetings {
		if m.NextRemindAt != nil && (next == nil || m.NextRemindAt.Before(*next)) {
			next = m.NextRemindAt
		}
	}
	if next == nil {
		return time.Time{}, false, nil
	}
	return *next, true, nil
}

func (f *fakeRepo) RemindersDue(_ context.Context, now time.Time) ([]*Meeting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sorted(func(m *Meeting) bool { return m.NextRemindAt != nil && !m.NextRemindAt.After(now) }), nil
}

func (f *fakeRepo) MarkReminded(_ context.Context, m *Meeting, sent time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	stored := f.meetings[m.ID]
	if stored.NextRemindAt == nil || !stored.NextRemindAt.Equal(sent) {
		return nil
	}
	stored.NextRemindAt, stored.NextOccurrence = m.NextRemindAt, m.NextOccurrence
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) DueTickets(_ context.Context, fromDate, toDate string) ([]DueTicket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []DueTicket
	for _, d := range f.due {
		if d.DueOn >= fromDate && d.DueOn <= toDate && f.reminded[d.TicketID] != d.DueOn {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeRepo) MarkTicketReminded(_ context.Context, ticketID, dueOn string, _ time.Time, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reminded[ticketID] = dueOn
	f.events = append(f.events, evts...)
	return nil
}

func (f *fakeRepo) topics() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.events))
	for i, e := range f.events {
		out[i] = e.Topic
	}
	return out
}

func (f *fakeRepo) lastEvent(t *testing.T) eventbus.OutboxEvent {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.events) == 0 {
		t.Fatal("no event was written")
	}
	return f.events[len(f.events)-1]
}

// fakeGate lets every member through a membership check and each person the actions listed for them.
type fakeGate struct {
	members []string
	held    map[string][]permissions.Action
}

func (g fakeGate) Require(ctx context.Context, workspaceID string, action permissions.Action) error {
	actor, _ := identity.ActorFromCtx(ctx)
	if !slices.Contains(g.members, actor.ID) {
		return fmt.Errorf("%w: workspace %s", apperrs.ErrNotFound, workspaceID)
	}
	if action == permissions.Member || slices.Contains(g.held[actor.ID], action) {
		return nil
	}
	return fmt.Errorf("%w: %s", apperrs.ErrForbidden, action)
}

type fakeChannels map[string]*Channel

func (f fakeChannels) Channel(_ context.Context, id string) (*Channel, error) {
	c, ok := f[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return c, nil
}

type fakeMembers []string

func (f fakeMembers) ListMemberUserIDs(context.Context, string) ([]string, error) { return f, nil }

type fakePeople map[string]Person

func (f fakePeople) Person(_ context.Context, userID string) (Person, error) {
	p, ok := f[userID]
	if !ok {
		return Person{}, apperrs.ErrNotFound
	}
	return p, nil
}

// fakeMailer keeps every mail it was asked to send, failing with err when it is set.
type fakeMailer struct {
	mu   sync.Mutex
	sent []Mail
	err  error
}

func (f *fakeMailer) Ready(context.Context) bool { return f.err == nil }

func (f *fakeMailer) Send(_ context.Context, m Mail) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, m)
	return nil
}

// fakeBotCheck passes only the token "solved" while siteKey is set, and every token while it is not.
type fakeBotCheck struct{ siteKey string }

func (f *fakeBotCheck) SiteKey(context.Context) string { return f.siteKey }

func (f *fakeBotCheck) Verify(_ context.Context, token string) error {
	if f.siteKey == "" || token == "solved" {
		return nil
	}
	return fmt.Errorf("%w: the bot check failed", apperrs.ErrInvalid)
}

type harness struct {
	svc    *Service
	repo   *fakeRepo
	mailer *fakeMailer
	bots   *fakeBotCheck
	now    time.Time
}

// newHarness wires a Service where alice and dave hold calendar:write, carol calendar:delete, and bob, erin nothing.
func newHarness() *harness {
	h := &harness{repo: newFakeRepo(), mailer: &fakeMailer{}, bots: &fakeBotCheck{}, now: fixedNow}
	people := []string{"alice", "bob", "carol", "dave", "erin"}
	h.svc = NewService(Config{
		Repo: h.repo,
		Gate: fakeGate{members: people, held: map[string][]permissions.Action{
			"alice": {permissions.CalendarWrite}, "dave": {permissions.CalendarWrite}, "carol": {permissions.CalendarDelete},
		}},
		Channels: fakeChannels{
			"vc-open":    {ID: "vc-open", WorkspaceID: "ws-1", Name: "standup", Voice: true},
			"vc-private": {ID: "vc-private", WorkspaceID: "ws-1", Name: "leads", Voice: true, Private: true, MemberIDs: []string{"alice", "bob"}},
			"ch-text":    {ID: "ch-text", WorkspaceID: "ws-1", Name: "general"},
			"vc-other":   {ID: "vc-other", WorkspaceID: "ws-2", Name: "elsewhere", Voice: true},
		},
		Members: fakeMembers(people),
		People: fakePeople{
			"alice": {Name: "Alice Smith", Login: "alice", Timezone: "Europe/London"},
			"bob":   {Name: "Bob Jones", Login: "b"},
			"dave":  {Name: "Dave Lee", Login: "dave"},
		},
		Mailer:      h.mailer,
		BotCheck:    h.bots,
		InstanceURL: func(context.Context) (string, error) { return "https://nexul.example.com", nil },
		BookingKey:  []byte("test-key"),
	})
	h.svc.now = func() time.Time { return h.now }
	return h
}

func as(t *testing.T, userID string) context.Context {
	return identity.WithActor(t.Context(), identity.Actor{ID: userID})
}

func standup() Details {
	return Details{
		Title: ptr("Standup"), StartsAt: ptr(at("2026-11-02T10:00:00Z")), EndsAt: ptr(at("2026-11-02T10:30:00Z")),
		InviteeIDs: ptr([]string{"bob"}),
	}
}
