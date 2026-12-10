package calendar

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWriteICS_KeepsTheFormatRules: every line ends CRLF and stays within 75 octets without splitting a character,
// TEXT escapes its four specials and drops control characters, timed events are UTC and due dates all-day.
func TestWriteICS_KeepsTheFormatRules(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC)
	london, err := time.LoadLocation("Europe/London")
	require.NoError(t, err)
	long := strings.Repeat("é", 60) + " ends here"
	events := []icsEvent{
		{UID: "m-1@nexul", Summary: `Plan; budget, Q1 \ draft` + "\r\nline two\x00\x0b\u0085\r", Start: time.Date(2026, 7, 1, 10, 0, 0, 0, london), End: time.Date(2026, 7, 1, 11, 0, 0, 0, london)},
		{UID: "ticket-t@nexul", Summary: long, Start: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), End: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), AllDay: true, URL: "https://example.com/tickets/t"},
	}
	out := string(writeICS(now, events))

	require.True(t, strings.HasSuffix(out, "END:VCALENDAR\r\n"))
	physical := strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n")
	for _, l := range physical {
		assert.NotContains(t, l, "\n", "a bare newline inside a line")
		assert.LessOrEqual(t, len(l), 75, "line %q", l)
		assert.True(t, utf8.ValidString(l), "a fold split a character in %q", l)
	}
	unfolded := strings.ReplaceAll(out, "\r\n ", "")

	for _, want := range []string{
		"DTSTAMP:20261210T093000Z",
		`SUMMARY:Plan\; budget\, Q1 \\ draft\nline two`,
		"DTSTART:20260701T090000Z", // 10:00 in London's summer time
		"DTEND:20260701T100000Z",
		"DTSTART;VALUE=DATE:20261231",
		"DTEND;VALUE=DATE:20270101",
		"SUMMARY:" + long,
		"UID:ticket-t@nexul",
		"URL:https://example.com/tickets/t",
	} {
		assert.Contains(t, unfolded, want+"\r\n")
	}
	assert.Equal(t, 2, strings.Count(out, "BEGIN:VEVENT\r\n"))
	assert.Equal(t, 1, strings.Count(out, "URL:"), "no URL line for an event without one")
}
