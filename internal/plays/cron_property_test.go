package plays

import (
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// TestCronNext_IsTheFirstMinuteAfterFromThatTheFieldsAllow checks next against a walk of every minute, in zones with
// daylight saving, over day-of-month, day-of-week and month fields that skip long stretches.
func TestCronNext_IsTheFirstMinuteAfterFromThatTheFieldsAllow(t *testing.T) {
	field := func(t *rapid.T, label string, options ...string) string {
		return rapid.SampledFrom(options).Draw(t, label)
	}
	rapid.Check(t, func(t *rapid.T) {
		expr := fmt.Sprintf("%s %s %s %s %s",
			field(t, "minute", "0", "15", "59", "30"),
			field(t, "hour", "*", "0", "1", "2", "3", "23", "*/6", "1,13", "2-4"),
			field(t, "dom", "*", "1", "15", "31", "1,15", "29"),
			field(t, "month", "*", "3", "2", "1-3", "feb,dec"),
			field(t, "dow", "*", "1", "0", "5", "mon-fri", "7"),
		)
		spec, err := parseCron(expr)
		if err != nil {
			return
		}
		loc, _ := time.LoadLocation(field(t, "zone", "UTC", "America/New_York", "Europe/London", "Australia/Lord_Howe", "America/Santiago")) //nolint:errcheck // each zone listed is in Go's tz database
		from := time.Date(rapid.IntRange(2026, 2027).Draw(t, "year"), time.Month(rapid.IntRange(1, 12).Draw(t, "month")),
			rapid.IntRange(1, 28).Draw(t, "day"), rapid.IntRange(0, 23).Draw(t, "hour"), rapid.IntRange(0, 59).Draw(t, "minute"), 0, 0, time.UTC).In(loc)

		got := spec.next(from)

		walk := from.Truncate(time.Minute).Add(time.Minute)
		var want time.Time
		for end := walk.AddDate(1, 0, 0); walk.Before(end); walk = walk.Add(time.Minute) {
			if spec.month&(1<<int(walk.Month())) != 0 && spec.dayMatches(walk) && spec.hour&(1<<walk.Hour()) != 0 && spec.minute&(1<<walk.Minute()) != 0 {
				want = walk
				break
			}
		}
		if want.IsZero() {
			return
		}
		if !got.Equal(want) {
			t.Fatalf("%q in %s after %s: next = %s, a walk of every minute finds %s", expr, loc, from, got, want)
		}
	})
}
