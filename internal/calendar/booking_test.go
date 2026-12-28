package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// openAlicePage puts alice's page online at /book/alice: Mondays 09:00 to 12:00 London time, 30 minute calls.
func openAlicePage(t *testing.T, h *harness) *BookingPage {
	t.Helper()
	p, err := h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{
		WorkspaceID: ptr("ws-1"), Enabled: ptr(true), Hours: ptr([]Window{{Day: 1, Start: "09:00", End: "12:00"}}),
		Link: ptr("https://meet.example.com/alice"), Email: ptr("alice@example.com"),
	})
	require.NoError(t, err)
	return p
}

func solved(t *testing.T, h *harness) (string, string) {
	t.Helper()
	c, err := h.svc.guard.challenge(h.now)
	require.NoError(t, err)
	for i := 0; ; i++ {
		if Solves(c.Token, strconv.Itoa(i), c.Bits) {
			return c.Token, strconv.Itoa(i)
		}
	}
}

func visitor(t *testing.T, h *harness, start string) BookingRequest {
	token, nonce := solved(t, h)
	return BookingRequest{
		StartsAt: at(start), Name: "Bob Jones", Company: "Acme", Email: "bob@example.com", Note: "About the pilot",
		Timezone: "America/New_York", Challenge: token, Nonce: nonce,
	}
}

func TestUpdateBookingPage_Refusals(t *testing.T) {
	tests := []struct {
		name  string
		actor string
		patch BookingPatch
		want  error
	}{
		{"a slug with capitals and spaces is cleaned, an underscore is not", "alice", BookingPatch{Slug: ptr("alice_smith")}, apperrs.ErrInvalid},
		{"a slug too short", "alice", BookingPatch{Slug: ptr("al")}, apperrs.ErrInvalid},
		{"a timezone that is not IANA", "alice", BookingPatch{Timezone: ptr("London")}, apperrs.ErrInvalid},
		{"hours that end before they start", "alice", BookingPatch{Hours: ptr([]Window{{Day: 1, Start: "12:00", End: "09:00"}})}, apperrs.ErrInvalid},
		{"hours on a day past Saturday", "alice", BookingPatch{Hours: ptr([]Window{{Day: 7, Start: "09:00", End: "10:00"}})}, apperrs.ErrInvalid},
		{"overlapping hours on one day", "alice", BookingPatch{Hours: ptr([]Window{{Day: 1, Start: "09:00", End: "12:00"}, {Day: 1, Start: "11:00", End: "13:00"}})}, apperrs.ErrInvalid},
		{"a clock that is not HH:MM", "alice", BookingPatch{Hours: ptr([]Window{{Day: 1, Start: "9am", End: "10:00"}})}, apperrs.ErrInvalid},
		{"a call too short", "alice", BookingPatch{DurationMinutes: ptr(2)}, apperrs.ErrInvalid},
		{"a negative buffer", "alice", BookingPatch{BufferMinutes: ptr(-5)}, apperrs.ErrInvalid},
		{"a notice past two weeks", "alice", BookingPatch{NoticeMinutes: ptr(30000)}, apperrs.ErrInvalid},
		{"a link that is not http", "alice", BookingPatch{Link: ptr("meet.example.com")}, apperrs.ErrInvalid},
		{"an email that is not one", "alice", BookingPatch{Email: ptr("alice at example")}, apperrs.ErrInvalid},
		{"online with no workspace", "alice", BookingPatch{Enabled: ptr(true)}, apperrs.ErrInvalid},
		{"a workspace the caller can't add meetings to", "bob", BookingPatch{WorkspaceID: ptr("ws-1")}, apperrs.ErrForbidden},
		{"no caller", "", BookingPatch{}, apperrs.ErrUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			_, err := h.svc.UpdateBookingPage(as(t, tt.actor), tt.patch)
			require.ErrorIs(t, err, tt.want)
			assert.Empty(t, h.repo.pages, "a refused change saves nothing")
		})
	}
}

// A page stays bookable while its person is a member, so losing calendar:write must not leave them unable to close it.
func TestUpdateBookingPage_WhoeverLostTheWorkspacesCalendarCanStillSwitchItOff(t *testing.T) {
	h := newHarness()
	p := openAlicePage(t, h)
	h.svc.gate = fakeGate{members: []string{"alice"}}

	_, err := h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{DurationMinutes: ptr(60)})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a page still online takes calls in the workspace")
	got, err := h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{Enabled: ptr(false), WorkspaceID: ptr(p.WorkspaceID)})
	require.NoError(t, err)
	assert.False(t, got.Enabled)
	_, err = h.svc.openPage(t.Context(), p.Slug)
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	_, err = h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{Enabled: ptr(true)})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "switching it back on needs it")
}

func TestUpdateBookingPage_SlugTaken(t *testing.T) {
	h := newHarness()
	_, err := h.svc.UpdateBookingPage(as(t, "dave"), BookingPatch{Slug: ptr("alice")})
	require.NoError(t, err)
	_, err = h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "alice is taken")
}

func TestMyBookingPage_StartsFromDefaultsAndKeepsOmittedFields(t *testing.T) {
	h := newHarness()
	p, err := h.svc.MyBookingPage(as(t, "bob"))
	require.NoError(t, err)
	assert.Equal(t, "b-calls", p.Slug, "a login too short for an address is padded")
	assert.Equal(t, "UTC", p.Timezone)
	assert.False(t, p.Enabled)
	assert.Len(t, p.Hours, 5, "weekdays nine to five")

	openAlicePage(t, h)
	p, err = h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{BufferMinutes: ptr(15)})
	require.NoError(t, err)
	assert.Equal(t, "Europe/London", p.Timezone, "the default timezone is the member's own")
	assert.Equal(t, "https://meet.example.com/alice", p.Link, "an omitted field keeps its value")
	assert.True(t, p.Enabled)
	assert.Equal(t, 15, p.BufferMinutes)
}

func TestSlots(t *testing.T) {
	monday := []Window{{Day: 1, Start: "09:00", End: "11:00"}}
	page := func(edit func(*BookingPage)) *BookingPage {
		p := &BookingPage{Timezone: "Europe/London", Hours: monday, DurationMinutes: 30}
		if edit != nil {
			edit(p)
		}
		return p
	}
	from, to := at("2026-11-01T00:00:00Z"), at("2026-11-03T00:00:00Z")
	busy := []Occurrence{{StartsAt: at("2026-11-02T10:00:00Z"), EndsAt: at("2026-11-02T10:30:00Z")}}
	tests := []struct {
		name string
		page *BookingPage
		now  time.Time
		busy []Occurrence
		want []string
	}{
		{"every slot of the hours", page(nil), from, nil, []string{"09:00", "09:30", "10:00", "10:30"}},
		{"a meeting takes its slot", page(nil), from, busy, []string{"09:00", "09:30", "10:30"}},
		{"the buffer widens a meeting both ways", page(func(p *BookingPage) { p.BufferMinutes = 15 }), from, busy, []string{"09:00"}},
		{"the notice hides what is too soon", page(func(p *BookingPage) { p.NoticeMinutes = 60 }), at("2026-11-02T08:45:00Z"), nil, []string{"10:00", "10:30"}},
		{"a call longer than what is left of the hours does not fit", page(func(p *BookingPage) { p.DurationMinutes = 45 }), from, nil, []string{"09:00", "09:45"}},
		{"hours are in the page's timezone", page(func(p *BookingPage) { p.Timezone = "America/New_York" }), from, nil, []string{"14:00", "14:30", "15:00", "15:30"}},
		{"no hours, no slots", page(func(p *BookingPage) { p.Hours = nil }), from, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, s := range tt.page.Slots(tt.now, tt.now, to, tt.page.callLength(), tt.busy) {
				assert.Equal(t, "2026-11-02", s.Format(time.DateOnly))
				got = append(got, s.Format("15:04"))
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestSlots_ADayWithoutMidnightIsOneDay: where clocks go forward at midnight, that day starts at 01:00.
func TestSlots_ADayWithoutMidnightIsOneDay(t *testing.T) {
	for zone, sunday := range map[string]string{"America/Santiago": "2027-09-05", "America/Havana": "2027-03-14"} {
		loc, err := time.LoadLocation(zone)
		require.NoError(t, err)
		day, err := time.ParseInLocation("2006-01-02 15:04", sunday+" 12:00", loc)
		require.NoError(t, err)
		p := &BookingPage{Timezone: zone, DurationMinutes: 60}
		for d := range 7 {
			p.Hours = append(p.Hours, Window{Day: d, Start: "09:00", End: "10:00"})
		}
		var got []string
		for _, s := range p.Slots(day.AddDate(0, 0, -2).Add(-6*time.Hour), day.AddDate(0, 0, -2).Add(-6*time.Hour), day.AddDate(0, 0, 2), p.callLength(), nil) {
			got = append(got, s.In(loc).Format("Mon 15:04"))
		}
		assert.Equal(t, []string{"Fri 09:00", "Sat 09:00", "Sun 09:00", "Mon 09:00", "Tue 09:00"}, got, zone)
	}
}

func TestBook_Refusals(t *testing.T) {
	tests := []struct {
		name string
		edit func(t *testing.T, h *harness, r *BookingRequest)
		slug string
		want error
	}{
		{"a filled hidden field", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Website = "https://spam.example.com" }, "alice", apperrs.ErrInvalid},
		{"no name", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Name = " " }, "alice", apperrs.ErrInvalid},
		{"a bad email", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Email = "bob" }, "alice", apperrs.ErrInvalid},
		{"a name over two lines", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Name = "Bob\nBcc: x@example.com" }, "alice", apperrs.ErrInvalid},
		{"a name over a line separator", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Name = "Bob\u2028Smith" }, "alice", apperrs.ErrInvalid},
		{"a name with a direction override", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Name = "Bob \u202emoc.elpmaxe" }, "alice", apperrs.ErrInvalid},
		{"a company with an escape sequence", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Company = "Acme\x1b[2J" }, "alice", apperrs.ErrInvalid},
		{"a note with a NUL", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Note = "see\x00 you" }, "alice", apperrs.ErrInvalid},
		{"a name that is not UTF-8", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Name = "Bob \xff" }, "alice", apperrs.ErrInvalid},
		{"a note too long", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Note = strings.Repeat("a", 1001) }, "alice", apperrs.ErrInvalid},
		{"an unsolved challenge", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Nonce = "x" }, "alice", apperrs.ErrInvalid},
		{"a forged challenge", func(_ *testing.T, _ *harness, r *BookingRequest) { r.Challenge = "aa.9999999999.bb" }, "alice", apperrs.ErrInvalid},
		{"an expired challenge", func(_ *testing.T, h *harness, _ *BookingRequest) { h.now = h.now.Add(2 * time.Hour) }, "alice", apperrs.ErrInvalid},
		{"a failed bot check", func(_ *testing.T, h *harness, r *BookingRequest) { h.bots.siteKey = "site-key"; r.Turnstile = "forged" }, "alice", apperrs.ErrInvalid},
		{"a time outside the hours", func(_ *testing.T, _ *harness, r *BookingRequest) { r.StartsAt = at("2026-11-02T13:00:00Z") }, "alice", apperrs.ErrConflict},
		{"a time off the slot grid", func(_ *testing.T, _ *harness, r *BookingRequest) { r.StartsAt = at("2026-11-02T09:10:00Z") }, "alice", apperrs.ErrConflict},
		{"a time already taken", func(t *testing.T, h *harness, _ *BookingRequest) {
			_, err := h.svc.Create(as(t, "alice"), "ws-1", Details{Title: ptr("Busy"), StartsAt: ptr(at("2026-11-02T09:00:00Z")), EndsAt: ptr(at("2026-11-02T09:30:00Z"))})
			require.NoError(t, err)
		}, "alice", apperrs.ErrConflict},
		{"a page that does not exist", nil, "nobody", apperrs.ErrNotFound},
		{"a page taken offline", func(t *testing.T, h *harness, _ *BookingRequest) {
			_, err := h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{Enabled: ptr(false)})
			require.NoError(t, err)
		}, "alice", apperrs.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			openAlicePage(t, h)
			req := visitor(t, h, "2026-11-02T09:00:00Z")
			if tt.edit != nil {
				tt.edit(t, h, &req)
			}
			before := len(h.repo.meetings)
			_, err := h.svc.Book(t.Context(), tt.slug, "203.0.113.7", req)
			require.ErrorIs(t, err, tt.want)
			assert.Len(t, h.repo.meetings, before, "a refused booking makes no meeting")
			assert.Empty(t, h.repo.bookings)
		})
	}
}

func TestBook_PageOfSomeoneWhoLeftTheWorkspaceIsGone(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	h.svc.members = fakeMembers{"bob"}
	_, err := h.svc.PublicBookingPage(t.Context(), "alice")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestBook_BotCheck(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	page, err := h.svc.PublicBookingPage(t.Context(), "alice")
	require.NoError(t, err)
	assert.Empty(t, page.TurnstileSiteKey, "without a Turnstile connector the form shows no widget")

	h.bots.siteKey = "site-key"
	page, err = h.svc.PublicBookingPage(t.Context(), "alice")
	require.NoError(t, err)
	assert.Equal(t, "site-key", page.TurnstileSiteKey)
	req := visitor(t, h, "2026-11-02T09:00:00Z")
	req.Turnstile = "solved"
	_, err = h.svc.Book(t.Context(), "alice", "203.0.113.7", req)
	require.NoError(t, err)
}

func TestBook_ChallengeSpendsOnce(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	req := visitor(t, h, "2026-11-02T09:00:00Z")
	_, err := h.svc.Book(t.Context(), "alice", "203.0.113.7", req)
	require.NoError(t, err)
	req.StartsAt = at("2026-11-02T09:30:00Z")
	_, err = h.svc.Book(t.Context(), "alice", "203.0.113.7", req)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "one solved challenge books once")
}

func TestBook_RateLimits(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	_, err := h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{Hours: ptr([]Window{{Day: 1, Start: "00:00", End: "24:00"}})})
	require.NoError(t, err)
	page, err := h.svc.PublicBookingPage(t.Context(), "alice")
	require.NoError(t, err)
	slots := page.Slots
	book := func(i int, addr string) error {
		req := visitor(t, h, slots[i].Format(time.RFC3339))
		_, err := h.svc.Book(t.Context(), "alice", addr, req)
		return err
	}
	for i := range bookingsPerAddress {
		require.NoError(t, book(i, "2001:db8:1:2::"+strconv.Itoa(i+1)))
	}
	require.ErrorIs(t, book(bookingsPerAddress, "2001:db8:1:2::9"), apperrs.ErrRateLimited, "one IPv6 network books five an hour")
	h.now = h.now.Add(time.Hour)
	for i := bookingsPerAddress; i < bookingsPerDay; i++ {
		require.NoError(t, book(i, "198.51.100."+strconv.Itoa(i)))
	}
	err = book(bookingsPerDay, "192.0.2.1")
	require.ErrorIs(t, err, apperrs.ErrRateLimited, "a page takes twenty a day whatever the address")
	assert.Contains(t, err.Error(), "no more bookings today")
}

// yieldingRepo lets the other visitors go on between a read of the busy times and the write made of it.
type yieldingRepo struct{ *fakeRepo }

func (y yieldingRepo) Busy(ctx context.Context, userID string, r RangeFilter) ([]*Meeting, error) {
	ms, err := y.fakeRepo.Busy(ctx, userID, r)
	runtime.Gosched()
	return ms, err
}

func TestBook_VisitorsAtOnce_OneGetsTheSlot(t *testing.T) {
	const visitors = 6
	for range 3 {
		h := newHarness()
		openAlicePage(t, h)
		h.svc.repo = yieldingRepo{h.repo}
		// oneWins has every visitor save at once: one is told it is theirs, the others that it is no longer free.
		oneWins := func(save func(i int) error) {
			errs := make([]error, visitors)
			var wg sync.WaitGroup
			for i := range visitors {
				wg.Go(func() { errs[i] = save(i) })
			}
			wg.Wait()
			won := 0
			for _, err := range errs {
				if err == nil {
					won++
					continue
				}
				assert.ErrorIs(t, err, apperrs.ErrConflict)
			}
			require.Equal(t, 1, won, "visitors told the slot is theirs")
		}

		reqs := make([]BookingRequest, visitors)
		for i := range reqs {
			reqs[i] = visitor(t, h, "2026-11-02T09:00:00Z")
		}
		oneWins(func(i int) error {
			_, err := h.svc.Book(t.Context(), "alice", "198.51.100."+strconv.Itoa(i), reqs[i])
			return err
		})

		var held []*BookingReceipt
		for i := range visitors {
			start := at("2026-11-09T09:00:00Z").Add(time.Duration(i) * 30 * time.Minute)
			b, err := h.svc.Book(t.Context(), "alice", "203.0.113."+strconv.Itoa(i), visitor(t, h, start.Format(time.RFC3339)))
			require.NoError(t, err)
			held = append(held, b)
		}
		oneWins(func(i int) error {
			_, err := h.svc.RescheduleBooking(t.Context(), held[i].ID, held[i].Token, at("2026-11-02T10:00:00Z"))
			return err
		})
	}
}

func TestBook_MakesTheMembersMeeting(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	receipt, err := h.svc.Book(t.Context(), "alice", "203.0.113.7", visitor(t, h, "2026-11-02T09:00:00Z"))
	require.NoError(t, err)
	assert.Equal(t, at("2026-11-02T09:30:00Z"), receipt.EndsAt)
	assert.NotEmpty(t, receipt.Token)

	m := h.repo.meetings[h.repo.bookings[receipt.ID].MeetingID]
	assert.Equal(t, "alice", m.OrganiserID)
	assert.Equal(t, "ws-1", m.WorkspaceID)
	assert.Equal(t, "Call with Bob Jones (Acme)", m.Title)
	assert.Equal(t, "https://meet.example.com/alice", m.Link, "the page's video link is the meeting's")
	assert.Contains(t, m.Notes, "bob@example.com")
	assert.Contains(t, m.Notes, "About the pilot")
	require.NotNil(t, m.NextRemindAt, "a booked call reminds its member like any meeting")

	ev := h.repo.lastEvent(t)
	assert.Equal(t, TopicMeetingCreated, ev.Topic)
	payload := ev.Payload.(MeetingEvent)
	assert.Equal(t, "Bob Jones", payload.BookedBy)
	assert.Equal(t, []string{"alice"}, payload.UserIDs)

	page, err := h.svc.PublicBookingPage(t.Context(), "alice")
	require.NoError(t, err)
	assert.NotContains(t, page.Slots, at("2026-11-02T09:00:00Z"), "a booked slot is no longer offered")
	assert.Equal(t, "Alice Smith", page.Name)
}

// betweenRepo lets someone else save right before a change's own write.
type betweenRepo struct {
	*fakeRepo
	before func()
}

func (b betweenRepo) Change(ctx context.Context, id string, change MeetingChange) error {
	b.before()
	return b.fakeRepo.Change(ctx, id, change)
}

func TestManageBooking_TheMemberChangedTheMeetingMeanwhile_KeepsBoth(t *testing.T) {
	for name, manage := range map[string]func(h *harness, r *BookingReceipt) error{
		"cancel": func(h *harness, r *BookingReceipt) error {
			_, err := h.svc.CancelBooking(t.Context(), r.ID, r.Token)
			return err
		},
		"move": func(h *harness, r *BookingReceipt) error {
			_, err := h.svc.RescheduleBooking(t.Context(), r.ID, r.Token, at("2026-11-02T10:00:00Z"))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness()
			openAlicePage(t, h)
			receipt, err := h.svc.Book(t.Context(), "alice", "203.0.113.7", visitor(t, h, "2026-11-02T09:00:00Z"))
			require.NoError(t, err)
			var id string
			for _, m := range h.repo.meetings {
				id = m.ID
			}
			h.svc.repo = betweenRepo{h.repo, func() { h.repo.meetings[id].Title = "Intro with Bob" }}
			require.NoError(t, manage(h, receipt))
			assert.Equal(t, "Intro with Bob", h.repo.meetings[id].Title)
			changed := h.repo.meetings[id]
			assert.True(t, changed.Cancelled() || changed.StartsAt.Equal(at("2026-11-02T10:00:00Z")))
		})
	}
}

// TestRescheduleBooking_ACallBookedLongerThanCallsAreNow: an hour's call moves only where an hour is free.
func TestRescheduleBooking_ACallBookedLongerThanCallsAreNow(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	_, err := h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{DurationMinutes: ptr(60)})
	require.NoError(t, err)
	receipt, err := h.svc.Book(t.Context(), "alice", "203.0.113.7", visitor(t, h, "2026-11-02T09:00:00Z"))
	require.NoError(t, err)
	_, err = h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{DurationMinutes: ptr(30)})
	require.NoError(t, err)
	mustCreate(t, h, Details{Title: ptr("Review"), StartsAt: ptr(at("2026-11-02T11:00:00Z")), EndsAt: ptr(at("2026-11-02T12:00:00Z"))})

	v, err := h.svc.ViewBooking(t.Context(), receipt.ID, receipt.Token)
	require.NoError(t, err)
	assert.Equal(t, []time.Time{at("2026-11-02T09:00:00Z"), at("2026-11-02T09:30:00Z"), at("2026-11-02T10:00:00Z")}, v.Slots[:3])
	_, err = h.svc.RescheduleBooking(t.Context(), receipt.ID, receipt.Token, at("2026-11-02T10:30:00Z"))
	require.ErrorIs(t, err, apperrs.ErrConflict, "it would run into the 11:00 meeting")
}

func TestPublicBookingPage_AMeetingJustOverKeepsItsBuffer(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	_, err := h.svc.UpdateBookingPage(as(t, "alice"), BookingPatch{BufferMinutes: ptr(30), NoticeMinutes: ptr(0)})
	require.NoError(t, err)
	mustCreate(t, h, Details{Title: ptr("Review"), StartsAt: ptr(at("2026-11-02T09:00:00Z")), EndsAt: ptr(at("2026-11-02T09:55:00Z"))})

	for _, now := range []string{"2026-11-02T09:50:00Z", "2026-11-02T09:56:00Z"} {
		h.now = at(now)
		page, err := h.svc.PublicBookingPage(t.Context(), "alice")
		require.NoError(t, err)
		assert.Equal(t, at("2026-11-02T10:30:00Z"), page.Slots[0], now)
	}
}

func TestManageBooking(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	receipt, err := h.svc.Book(t.Context(), "alice", "203.0.113.7", visitor(t, h, "2026-11-02T09:00:00Z"))
	require.NoError(t, err)

	_, err = h.svc.ViewBooking(t.Context(), receipt.ID, "wrong")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a wrong token finds nothing")
	_, err = h.svc.CancelBooking(t.Context(), receipt.ID, "")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	v, err := h.svc.ViewBooking(t.Context(), receipt.ID, receipt.Token)
	require.NoError(t, err)
	assert.Equal(t, "Bob Jones", v.VisitorName)
	assert.Contains(t, v.Slots, at("2026-11-02T09:00:00Z"), "its own slot is one it may stay in")

	_, err = h.svc.RescheduleBooking(t.Context(), receipt.ID, receipt.Token, at("2026-11-02T15:00:00Z"))
	require.ErrorIs(t, err, apperrs.ErrConflict, "it moves only to a free slot")
	v, err = h.svc.RescheduleBooking(t.Context(), receipt.ID, receipt.Token, at("2026-11-02T10:00:00Z"))
	require.NoError(t, err)
	assert.Equal(t, at("2026-11-02T10:30:00Z"), v.EndsAt)
	assert.Equal(t, TopicMeetingUpdated, h.repo.lastEvent(t).Topic)
	assert.Equal(t, at("2026-11-02T10:00:00Z"), h.repo.lastEvent(t).Payload.(MeetingEvent).Moved.StartsAt, "others in the call are told too")

	v, err = h.svc.CancelBooking(t.Context(), receipt.ID, receipt.Token)
	require.NoError(t, err)
	assert.True(t, v.Cancelled)
	assert.Empty(t, v.Slots)
	assert.Equal(t, TopicMeetingCancelled, h.repo.lastEvent(t).Topic)
	assert.Equal(t, "Bob Jones", h.repo.lastEvent(t).Payload.(MeetingEvent).BookedBy)

	events := len(h.repo.events)
	_, err = h.svc.CancelBooking(t.Context(), receipt.ID, receipt.Token)
	require.NoError(t, err)
	assert.Len(t, h.repo.events, events, "cancelling twice says nothing new")
	_, err = h.svc.RescheduleBooking(t.Context(), receipt.ID, receipt.Token, at("2026-11-02T11:00:00Z"))
	require.ErrorIs(t, err, apperrs.ErrConflict, "a cancelled call can't move")

	h.now = at("2026-11-02T10:05:00Z")
	_, err = h.svc.CancelBooking(t.Context(), receipt.ID, receipt.Token)
	require.NoError(t, err)
}

func TestCancelBooking_OnceTheCallIsOver_IsRefusedAndMailsNobody(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	receipt, _ := bookAndEvent(t, h)
	events := len(h.repo.events)
	h.now = at("2026-11-02T09:30:00Z")
	_, err := h.svc.CancelBooking(t.Context(), receipt.ID, receipt.Token)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Len(t, h.repo.events, events)

	h.now = at("2026-11-02T09:10:00Z")
	v, err := h.svc.CancelBooking(t.Context(), receipt.ID, receipt.Token)
	require.NoError(t, err, "one still going can be called off")
	assert.True(t, v.Cancelled)
}

func bookAndEvent(t *testing.T, h *harness) (*BookingReceipt, eventbus.Event) {
	t.Helper()
	receipt, err := h.svc.Book(t.Context(), "alice", "203.0.113.7", visitor(t, h, "2026-11-02T09:00:00Z"))
	require.NoError(t, err)
	return receipt, asBusEvent(t, h.repo.lastEvent(t))
}

func asBusEvent(t *testing.T, ev eventbus.OutboxEvent) eventbus.Event {
	payload, err := json.Marshal(ev.Payload)
	require.NoError(t, err)
	return eventbus.Event{ID: ev.ID, Topic: ev.Topic, Payload: payload}
}

// mailBoth runs the event through both consumers that mail about it: the visitor's, then the member's.
func mailBoth(t *testing.T, h *harness, ev eventbus.Event) {
	t.Helper()
	require.NoError(t, h.svc.HandleBookingMail(t.Context(), ev))
	require.NoError(t, h.svc.HandleBookingMemberMail(t.Context(), ev))
}

func TestHandleBookingMail(t *testing.T) {
	t.Run("a booking emails the visitor and the member, each with an invite", func(t *testing.T) {
		h := newHarness()
		openAlicePage(t, h)
		receipt, ev := bookAndEvent(t, h)
		mailBoth(t, h, ev)
		require.Len(t, h.mailer.sent, 2)
		toVisitor, toMember := h.mailer.sent[0], h.mailer.sent[1]
		assert.Equal(t, "bob@example.com", toVisitor.To)
		assert.Equal(t, "Your call with Alice Smith is booked", toVisitor.Subject)
		assert.Contains(t, toVisitor.Text, "Monday 2 November 2026, 04:00 to 04:30 (America/New_York)", "the visitor reads their own time")
		assert.Contains(t, toVisitor.Text, "https://meet.example.com/alice")
		assert.Contains(t, toVisitor.Text, "https://nexul.example.com/book/alice/manage/"+receipt.ID+"#"+receipt.Token)
		invite := string(toVisitor.Invite)
		assert.Contains(t, invite, "METHOD:REQUEST\r\n")
		assert.Contains(t, invite, "UID:"+receipt.ID+"@nexul.example.com\r\n")
		assert.Contains(t, invite, "DTSTART:20261102T090000Z\r\n")
		assert.Contains(t, invite, "SUMMARY:Call with Alice Smith\r\n")
		assert.Contains(t, invite, `ORGANIZER;CN="Alice Smith":mailto:alice@example.com`)
		for _, line := range strings.Split(invite, "\r\n") {
			assert.LessOrEqual(t, len(line), 75, "every invite line is folded")
		}
		assert.Equal(t, "alice@example.com", toMember.To)
		assert.Equal(t, "Bob Jones (Acme) booked a call", toMember.Subject)
		assert.Contains(t, toMember.Text, "About the pilot")
		unfold := func(b []byte) string { return strings.ReplaceAll(string(b), "\r\n ", "") }
		assert.NotContains(t, unfold(toMember.Invite), receipt.Token, "the visitor's cancel link stays theirs")
		assert.Contains(t, unfold(toVisitor.Invite), receipt.Token)
	})
	t.Run("a cancel sends a cancelling invite and no link to manage it", func(t *testing.T) {
		h := newHarness()
		openAlicePage(t, h)
		receipt, _ := bookAndEvent(t, h)
		_, err := h.svc.CancelBooking(t.Context(), receipt.ID, receipt.Token)
		require.NoError(t, err)
		mailBoth(t, h, asBusEvent(t, h.repo.lastEvent(t)))
		require.Len(t, h.mailer.sent, 2)
		assert.Equal(t, "CANCEL", h.mailer.sent[0].Method)
		assert.Contains(t, string(h.mailer.sent[0].Invite), "STATUS:CANCELLED")
		assert.NotContains(t, h.mailer.sent[0].Text, "/manage/")
		assert.Equal(t, "Bob Jones (Acme) cancelled their call", h.mailer.sent[1].Subject)
	})
	t.Run("a change the member made in Nexul emails only the visitor", func(t *testing.T) {
		h := newHarness()
		openAlicePage(t, h)
		receipt, _ := bookAndEvent(t, h)
		_, err := h.svc.Update(as(t, "alice"), h.repo.bookings[receipt.ID].MeetingID, Change{Details: Details{StartsAt: ptr(at("2026-11-02T11:00:00Z")), EndsAt: ptr(at("2026-11-02T11:30:00Z"))}})
		require.NoError(t, err)
		mailBoth(t, h, asBusEvent(t, h.repo.lastEvent(t)))
		require.Len(t, h.mailer.sent, 1)
		assert.Equal(t, "Your call with Alice Smith has changed", h.mailer.sent[0].Subject)
	})
	t.Run("a change to what only the member sees emails nobody", func(t *testing.T) {
		h := newHarness()
		openAlicePage(t, h)
		receipt, _ := bookAndEvent(t, h)
		id := h.repo.bookings[receipt.ID].MeetingID
		_, err := h.svc.Update(as(t, "alice"), id, Change{Details: Details{Notes: ptr("Ask about the budget"), AddInviteeIDs: []string{"dave"}}})
		require.NoError(t, err)
		mailBoth(t, h, asBusEvent(t, h.repo.lastEvent(t)))
		assert.Empty(t, h.mailer.sent)
		_, err = h.svc.Update(as(t, "alice"), id, Change{Details: Details{Link: ptr("https://meet.example.com/room-2")}})
		require.NoError(t, err)
		mailBoth(t, h, asBusEvent(t, h.repo.lastEvent(t)))
		require.Len(t, h.mailer.sent, 1)
		assert.Contains(t, h.mailer.sent[0].Text, "room-2")
	})
	t.Run("a call a colleague cancelled is not told as the visitor's doing", func(t *testing.T) {
		h := newHarness()
		openAlicePage(t, h)
		receipt, _ := bookAndEvent(t, h)
		id := h.repo.bookings[receipt.ID].MeetingID
		_, err := h.svc.Update(as(t, "alice"), id, Change{Details: Details{AddInviteeIDs: []string{"carol"}}})
		require.NoError(t, err)
		_, err = h.svc.Update(as(t, "carol"), id, Change{Cancelled: ptr(true)})
		require.NoError(t, err)
		mailBoth(t, h, asBusEvent(t, h.repo.lastEvent(t)))
		require.Len(t, h.mailer.sent, 2)
		assert.Equal(t, "Your call with Bob Jones (Acme) is cancelled", h.mailer.sent[1].Subject)
		assert.NotContains(t, h.mailer.sent[1].Text, "booking page")
	})
	t.Run("a meeting no booking made sends nothing", func(t *testing.T) {
		h := newHarness()
		_, err := h.svc.Create(as(t, "alice"), "ws-1", standup())
		require.NoError(t, err)
		mailBoth(t, h, asBusEvent(t, h.repo.lastEvent(t)))
		assert.Empty(t, h.mailer.sent)
	})
	t.Run("without an email connector the booking still stands and nothing retries", func(t *testing.T) {
		h := newHarness()
		openAlicePage(t, h)
		_, ev := bookAndEvent(t, h)
		h.mailer.err = ErrMailOff
		mailBoth(t, h, ev)
	})
	t.Run("a failed send to the visitor retries", func(t *testing.T) {
		h := newHarness()
		openAlicePage(t, h)
		_, ev := bookAndEvent(t, h)
		h.mailer.err = context.DeadlineExceeded
		require.ErrorIs(t, h.svc.HandleBookingMail(t.Context(), ev), apperrs.ErrRetryable)
	})
	t.Run("a payload that is not a meeting event is dead-lettered", func(t *testing.T) {
		h := newHarness()
		err := h.svc.HandleBookingMail(t.Context(), eventbus.Event{Topic: TopicMeetingCreated, Payload: []byte("{")})
		require.ErrorIs(t, err, apperrs.ErrFatal)
	})
}

func TestICSText(t *testing.T) {
	assert.Equal(t, `a\, b\; c\\d\nnext`, icsText("a, b; c\\d\r\nnext"))
	assert.Equal(t, `"Bob Jones"`, icsParam("Bob \"Jones\"\r\n"))
	folded := icsFold(strings.Repeat("é", 50))
	for _, line := range strings.Split(folded, "\r\n") {
		assert.LessOrEqual(t, len(line), 75)
	}
	assert.Equal(t, strings.Repeat("é", 50), strings.ReplaceAll(folded, "\r\n ", ""))
}

func TestSlugOf(t *testing.T) {
	assert.Equal(t, "alice-smith", slugOf("Alice_Smith"))
	assert.Equal(t, "al-calls", slugOf("al"))
	assert.Equal(t, "calls", slugOf("--"))
	assert.Len(t, slugOf(strings.Repeat("a", 60)), 32)
}

// downPages cannot find a booking page by its address.
type downPages struct{ Repo }

func (downPages) BookingPageBySlug(context.Context, string) (*BookingPage, error) {
	return nil, errors.New("disk I/O error")
}

func TestRescheduleBooking_WhenThePageCannotBeRead_DoesNotCallItOff(t *testing.T) {
	h := newHarness()
	openAlicePage(t, h)
	receipt, err := h.svc.Book(t.Context(), "alice", "203.0.113.7", visitor(t, h, "2026-11-02T09:00:00Z"))
	require.NoError(t, err)
	h.svc.repo = downPages{h.repo}
	_, err = h.svc.RescheduleBooking(t.Context(), receipt.ID, receipt.Token, at("2026-11-02T10:00:00Z"))
	require.ErrorContains(t, err, "disk I/O error", "told the page is off, the visitor would cancel")
	assert.NotErrorIs(t, err, apperrs.ErrConflict)
}
