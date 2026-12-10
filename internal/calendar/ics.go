package calendar

import (
	"bytes"
	"time"
)

// icsEvent is one VEVENT of a feed: a timed one in UTC, or an all-day one from Start's date up to End's.
type icsEvent struct {
	UID     string
	Summary string
	URL     string
	Start   time.Time
	End     time.Time
	AllDay  bool
}

// writeICS renders events as an RFC 5545 calendar, stamped at now.
func writeICS(now time.Time, events []icsEvent) []byte {
	var b bytes.Buffer
	stamp := icsTime(now)
	line(&b, "BEGIN:VCALENDAR")
	line(&b, "VERSION:2.0")
	line(&b, "PRODID:-//Nexul//Calendar feed//EN")
	line(&b, "CALSCALE:GREGORIAN")
	line(&b, "METHOD:PUBLISH")
	line(&b, "X-WR-CALNAME:Nexul")
	// A hint only: each calendar app picks its own refresh, and these are the two fields the common ones read.
	line(&b, "REFRESH-INTERVAL;VALUE=DURATION:PT1H")
	line(&b, "X-PUBLISHED-TTL:PT1H")
	for _, e := range events {
		line(&b, "BEGIN:VEVENT")
		line(&b, "UID:"+icsText(e.UID))
		line(&b, "DTSTAMP:"+stamp)
		if e.AllDay {
			line(&b, "DTSTART;VALUE=DATE:"+e.Start.Format("20060102"))
			line(&b, "DTEND;VALUE=DATE:"+e.End.Format("20060102"))
		}
		if !e.AllDay {
			line(&b, "DTSTART:"+icsTime(e.Start))
			line(&b, "DTEND:"+icsTime(e.End))
		}
		line(&b, "SUMMARY:"+icsText(e.Summary))
		if e.URL != "" {
			line(&b, "URL:"+icsURL(e.URL))
		}
		line(&b, "END:VEVENT")
	}
	line(&b, "END:VCALENDAR")
	return b.Bytes()
}

func line(b *bytes.Buffer, s string) {
	b.WriteString(icsFold(s))
	b.WriteString("\r\n")
}
