package calendar

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestBooking_AnAcceptedVisitor_IsNamedOnOnePlainLine: a visitor is anyone, and lands in a member's calendar title.
func TestBooking_AnAcceptedVisitor_IsNamedOnOnePlainLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := BookingRequest{Name: fencetest.Line(t, "name"), Company: fencetest.Line(t, "company"), Email: "alice@example.com"}
		if r.normalize(); r.validate() != nil {
			t.Skip("refused")
		}
		for _, shown := range []string{r.Name, r.Company} {
			fencetest.OneLine(t, shown, func(s string) string {
				again := BookingRequest{Name: s}
				again.normalize()
				return again.Name
			})
		}
	})
}

// TestCalendar_WhateverAnEventHolds_AddsNoProperty: a line break in a title, a name or a link would start a property of its
// writer's choosing, such as an attendee, in everyone's calendar.
func TestCalendar_WhateverAnEventHolds_AddsNoProperty(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	write := func(title, name, link string) [2]string {
		m := &Meeting{Title: title, Link: link, StartsAt: at, EndsAt: at.Add(time.Hour)}
		in := mailInput{b: &Booking{ID: "b1", Name: name, Email: "alice@example.com"}, m: m, now: at}
		return [2]string{
			properties(writeICS(at, []icsEvent{{UID: "m1", Summary: title, URL: link, Start: m.StartsAt, End: m.EndsAt}})),
			properties(invite(in, title, "bob@example.com", name, "")),
		}
	}
	plain := write("Standup", "Alice", "https://meet.example.com/a")
	rapid.Check(t, func(t *rapid.T) {
		link := strings.ToValidUTF8("https://meet.example.com/#"+fencetest.Line(t, "link"), "")
		require.Equal(t, plain, write(fencetest.Line(t, "title"), fencetest.Line(t, "name"), link))
		if validLink(link) == nil {
			require.Equal(t, link, icsURL(link), "an accepted link is written as it was given")
		}
	})
}

// properties are the names of a calendar file's lines, any line break a reader may take for one counted.
func properties(ics []byte) string {
	text := strings.NewReplacer("\r\n ", "", "\r\n", "\n", "\r", "\n").Replace(string(ics))
	var names []string
	for l := range strings.SplitSeq(text, "\n") {
		name, _, _ := strings.Cut(l, ":")
		name, _, _ = strings.Cut(name, ";")
		names = append(names, name)
	}
	return strings.Join(names, " ")
}
