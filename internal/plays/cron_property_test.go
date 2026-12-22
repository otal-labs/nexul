package plays

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// walkNext is next read off the clock on the wall: the first minute after from and before end whose fields the spec
// allows and that the wall has not shown before, or showed at least an hour ago when the spec takes every hour.
func walkNext(spec cronSpec, from, end time.Time) time.Time {
	shows := func(t time.Time) string { return t.Format("2006-01-02 15:04") }
	shownBefore := func(t time.Time) bool {
		for ago := time.Minute; ago <= 3*time.Hour; ago += time.Minute {
			if shows(t.Add(-ago)) == shows(t) {
				return ago < time.Hour || spec.hour != 1<<24-1
			}
		}
		return false
	}
	for walk := from.Truncate(time.Minute).Add(time.Minute); walk.Before(end); walk = walk.Add(time.Minute) {
		if spec.minute&(1<<walk.Minute()) != 0 && spec.hour&(1<<walk.Hour()) != 0 && spec.month&(1<<int(walk.Month())) != 0 &&
			spec.dayMatches(walk) && !shownBefore(walk) {
			return walk
		}
	}
	return time.Time{}
}

// TestCronNext_IsTheFirstMinuteAfterFromThatTheFieldsAllow checks next against a walk of every minute, in zones with
// daylight saving, over day-of-month, day-of-week and month fields that skip long stretches.
func TestCronNext_IsTheFirstMinuteAfterFromThatTheFieldsAllow(t *testing.T) {
	field := func(t *rapid.T, label string, options ...string) string {
		return rapid.SampledFrom(options).Draw(t, label)
	}
	rapid.Check(t, func(rt *rapid.T) {
		expr := fmt.Sprintf("%s %s %s %s %s",
			field(rt, "minute", "0", "15", "59", "30"),
			field(rt, "hour", "*", "0", "1", "2", "3", "23", "*/6", "1,13", "2-4"),
			field(rt, "dom", "*", "1", "15", "31", "1,15", "29"),
			field(rt, "month", "*", "3", "2", "1-3", "feb,dec"),
			field(rt, "dow", "*", "1", "0", "5", "mon-fri", "7"),
		)
		spec, err := parseCron(expr)
		if err != nil {
			return
		}
		loc, _ := time.LoadLocation(field(rt, "zone", "UTC", "America/New_York", "Europe/London", "Australia/Lord_Howe", "America/Santiago")) //nolint:errcheck // each zone listed is in Go's tz database
		from := time.Date(rapid.IntRange(2026, 2027).Draw(rt, "year"), time.Month(rapid.IntRange(1, 12).Draw(rt, "month")),
			rapid.IntRange(1, 28).Draw(rt, "day"), rapid.IntRange(0, 23).Draw(rt, "hour"), rapid.IntRange(0, 59).Draw(rt, "minute"), 0, 0, time.UTC).In(loc)

		want := walkNext(spec, from, from.AddDate(1, 0, 0))
		if want.IsZero() {
			return
		}
		if got := nextWithin(t, spec, from); !got.Equal(want) {
			rt.Fatalf("%q in %s after %s: next = %s, a walk of every minute finds %s", expr, loc, from, got, want)
		}
	})
}

// clockChanges are when each zone's clocks go forward and back in 2027: by an hour, by half of one, and at midnight.
func clockChanges(t *testing.T) []time.Time {
	t.Helper()
	var out []time.Time
	for _, zone := range []string{"America/New_York", "Australia/Lord_Howe", "America/Santiago", "Africa/Cairo"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		_, at := time.Date(2027, 1, 1, 0, 0, 0, 0, loc).ZoneBounds()
		for at.Year() == 2027 {
			out = append(out, at)
			_, at = at.ZoneBounds()
		}
	}
	if len(out) != 8 {
		t.Fatalf("%d clock changes, want two in each of four zones", len(out))
	}
	return out
}

// TestCronNext_AroundEveryClockChange_IsTheFirstMinuteTheFieldsAllow holds each drawn schedule to the walk at every
// clock change: a start drawn from whole years rarely comes near one, and two bugs there passed the property above.
func TestCronNext_AroundEveryClockChange_IsTheFirstMinuteTheFieldsAllow(t *testing.T) {
	changes := clockChanges(t)
	rapid.Check(t, func(rt *rapid.T) {
		minute := rapid.SampledFrom([]string{"0", "15", "30", "59"}).Draw(rt, "minute")
		// The hours the clocks show last before the change (L), the one after it (N) and first after the change (F).
		hour := rapid.SampledFrom([]string{"L", "N", "F", "L,N", "*", "*/6", "2-4", "0,12"}).Draw(rt, "hour")
		// The day of the change (D), as its date or its weekday (W).
		days := rapid.SampledFrom([]string{"* * *", "* * *", "D * *", "* * W"}).Draw(rt, "days")
		before := time.Duration(rapid.IntRange(-2*60, 26*60).Draw(rt, "minutes before the change")) * time.Minute
		for _, change := range changes {
			last := change.Add(-time.Minute).Hour()
			expr := strings.NewReplacer("L", fmt.Sprint(last), "N", fmt.Sprint((last+1)%24), "F", fmt.Sprint(change.Hour()),
				"D", fmt.Sprint(change.Day()), "W", fmt.Sprint(int(change.Weekday()))).Replace(minute + " " + hour + " " + days)
			spec, err := parseCron(expr)
			if err != nil {
				rt.Fatal(err)
			}
			from := change.Add(-before)
			end := change.Add(26 * time.Hour)
			got, want := nextWithin(t, spec, from), walkNext(spec, from, end)
			if want.IsZero() && !got.Before(end) {
				continue
			}
			if !got.Equal(want) {
				rt.Fatalf("%q in %s after %s: next = %s, a walk of every minute finds %s", expr, change.Location(), from, got, want)
			}
		}
	})
}
