package calendar

import (
	"strings"
	"testing"
	"time"
)

// FuzzWriteICS: what the feed writes parses: every physical line fits 75 octets, and unfolded, each event holds exactly
// the properties written for it, whatever its title, id or link holds, a link stored before validLink refused any.
func FuzzWriteICS(f *testing.F) {
	f.Add("Standup; with, commas\\", "m1", "https://meet.example.com/a", int64(1700000000), true)
	f.Add("x\r\nATTENDEE:mailto:eve@example.com\r\nEND:VEVENT", "u\n2", "https://e.example.com/\r\nX:y", int64(-1), false)
	f.Add(strings.Repeat("é", 60), "", "", int64(253402300799), false)
	f.Fuzz(func(t *testing.T, summary, uid, link string, unix int64, allDay bool) {
		start := time.Unix(unix%(1<<34), 0)
		out := string(writeICS(time.Unix(0, 0), []icsEvent{{UID: uid, Summary: summary, URL: link, Start: start, End: start.Add(time.Hour), AllDay: allDay}}))
		if !strings.HasSuffix(out, "\r\n") {
			t.Fatalf("feed does not end a line")
		}
		var props []string
		for _, physical := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
			if len(physical) > 75 || strings.ContainsAny(physical, "\r\n") {
				t.Fatalf("line %q is over 75 octets or holds a break", physical)
			}
			if strings.HasPrefix(physical, " ") {
				continue
			}
			name, _, _ := strings.Cut(physical, ":")
			props = append(props, name)
		}
		want := "BEGIN VERSION PRODID CALSCALE METHOD X-WR-CALNAME REFRESH-INTERVAL;VALUE=DURATION X-PUBLISHED-TTL BEGIN UID DTSTAMP DTSTART DTEND SUMMARY"
		if allDay {
			want = strings.Replace(want, "DTSTART DTEND", "DTSTART;VALUE=DATE DTEND;VALUE=DATE", 1)
		}
		if link != "" {
			want += " URL"
		}
		want += " END END"
		if got := strings.Join(props, " "); got != want {
			t.Fatalf("properties %q, want %q", got, want)
		}
	})
}
