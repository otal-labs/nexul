package calendar

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type bookingPageResult struct {
	URL             string   `json:"url"`
	Slug            string   `json:"slug"`
	Enabled         bool     `json:"enabled"`
	WorkspaceID     string   `json:"workspace_id"`
	Timezone        string   `json:"timezone"`
	Hours           []Window `json:"hours"`
	DurationMinutes int      `json:"duration_minutes"`
	BufferMinutes   int      `json:"buffer_minutes"`
	NoticeMinutes   int      `json:"notice_minutes"`
	Link            string   `json:"link"`
	Email           string   `json:"email"`
	EmailReady      bool     `json:"email_ready"`
}

type bookingPageGetIn struct{}

type bookingPageUpdateIn struct {
	WorkspaceID     *string   `json:"workspace_id,omitempty" jsonschema:"Where booked calls land, from workspace_list; needs calendar:write."`
	Slug            *string   `json:"slug,omitempty" jsonschema:"The address /book/<slug>: 3 to 40 lowercase letters, digits and dashes."`
	Enabled         *bool     `json:"enabled,omitempty" jsonschema:"true puts the page online, false takes it offline."`
	Timezone        *string   `json:"timezone,omitempty" jsonschema:"The hours' IANA timezone, such as Europe/London."`
	Hours           *[]Window `json:"hours,omitempty" jsonschema:"The weekly hours, replacing all of them; empty takes no calls."`
	DurationMinutes *int      `json:"duration_minutes,omitempty" jsonschema:"Call length, 5 to 240 minutes."`
	BufferMinutes   *int      `json:"buffer_minutes,omitempty" jsonschema:"Minutes kept free around every meeting, 0 to 240."`
	NoticeMinutes   *int      `json:"notice_minutes,omitempty" jsonschema:"Minutes from now before a call can start, 0 to 20160."`
	Link            *string   `json:"link,omitempty" jsonschema:"The video call address booked calls take place at; empty clears it."`
	Email           *string   `json:"email,omitempty" jsonschema:"Where your own invites go; empty sends none."`
}

func (s *Service) bookingPageResult(ctx context.Context, p *BookingPage) (bookingPageResult, error) {
	link, err := s.BookingURL(ctx, p.Slug)
	if err != nil {
		return bookingPageResult{}, err
	}
	return bookingPageResult{
		URL: link, Slug: p.Slug, Enabled: p.Enabled, WorkspaceID: p.WorkspaceID, Timezone: p.Timezone, Hours: p.Hours,
		DurationMinutes: p.DurationMinutes, BufferMinutes: p.BufferMinutes, NoticeMinutes: p.NoticeMinutes, Link: p.Link, Email: p.Email,
		EmailReady: s.MailReady(ctx),
	}, nil
}

func bookingPageGetTool(s *Service) mcptool.Tool {
	return mcptool.New("booking_page_get", "Get booking page",
		"Returns your booking page, the public page at url where people outside Nexul book a call with you. "+
			"Its availability is weekly hours in a timezone, call length, buffer and notice, less your meetings in every workspace. "+
			"Without a saved page it returns the offline default. Booked calls are meetings, listed by meeting_list.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, _ bookingPageGetIn) (any, error) {
			p, err := s.MyBookingPage(ctx)
			if err != nil {
				return nil, err
			}
			return s.bookingPageResult(ctx, p)
		})
}

func bookingPageUpdateTool(s *Service) mcptool.Tool {
	return mcptool.New("booking_page_update", "Update booking page",
		"Changes your booking page, its availability and whether it is online. "+
			"Online needs workspace_id, where each booked call becomes a meeting you organise, the visitor's details in its notes. "+
			"With an email connector, both sides get a calendar invite, the visitor's with a cancel and reschedule link. Returns the page.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in bookingPageUpdateIn) (any, error) {
			p, err := s.UpdateBookingPage(ctx, BookingPatch(in))
			if err != nil {
				return nil, err
			}
			return s.bookingPageResult(ctx, p)
		})
}
