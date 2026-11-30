package plays

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// TestCronNext_IsTheFirstMinuteAfterFromThatTheFieldsAllow checks next against a walk of every minute, in zones with
// daylight saving, over day-of-month, day-of-week and month fields that skip long stretches.
func TestCronNext_IsTheFirstMinuteAfterFromThatTheFieldsAllow(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	pick := func(options ...string) string { return options[rng.IntN(len(options))] }
	zones := []string{"UTC", "America/New_York", "Europe/London", "Australia/Lord_Howe"}
	for range 80 {
		expr := fmt.Sprintf("%s %s %s %s %s",
			pick("0", "15", "59", "30"),
			pick("*", "0", "1", "2", "3", "23", "*/6", "1,13", "2-4"),
			pick("*", "*", "1", "15", "31", "1,15", "29"),
			pick("*", "*", "*", "3", "2", "1-3", "feb,dec"),
			pick("*", "*", "1", "0", "5", "mon-fri", "7"),
		)
		spec, err := parseCron(expr)
		if err != nil {
			continue
		}
		loc, _ := time.LoadLocation(zones[rng.IntN(len(zones))])
		from := time.Date(2026+rng.IntN(2), time.Month(1+rng.IntN(12)), 1+rng.IntN(28), rng.IntN(24), rng.IntN(60), 0, 0, time.UTC).In(loc)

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
			continue
		}
		if !got.Equal(want) {
			t.Fatalf("%q in %s after %s: next = %s, a walk of every minute finds %s", expr, loc, from, got, want)
		}
	}
}
