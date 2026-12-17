package chat

import (
	"testing"
	"time"

	"pgregory.net/rapid"
)

// TestNextAfter_IsTheFirstSlotAfterTheTimeWhateverThePast walks every slot from the start, which the repeat's skip over
// a long past must never step past, across zones with daylight saving and months that lack the start's day.
func TestNextAfter_IsTheFirstSlotAfterTheTimeWhateverThePast(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rapid.Check(t, func(t *rapid.T) {
		m := &ScheduledMessage{
			StartsAt: base.Add(time.Duration(rapid.IntRange(0, 60*24*30-1).Draw(t, "startHours")) * time.Hour).
				Add(time.Duration(rapid.IntRange(0, 59).Draw(t, "startMinutes")) * time.Minute),
			Repeats:  rapid.SampledFrom([]Repeat{RepeatDaily, RepeatWeekly, RepeatMonthly}).Draw(t, "repeats"),
			Timezone: rapid.SampledFrom([]string{"UTC", "Europe/London", "America/New_York", "Pacific/Auckland", "Asia/Kolkata", "Nowhere/Land"}).Draw(t, "zone"),
		}
		after := m.StartsAt.Add(time.Duration(rapid.IntRange(-24*30, 24*365*5-24*30-1).Draw(t, "afterHours")) * time.Hour)

		got, ok := m.NextAfter(after)

		loc, err := time.LoadLocation(m.Timezone)
		if err != nil {
			loc = time.UTC
		}
		start := m.StartsAt.In(loc)
		var want time.Time
		for k := 0; k < maxRepeatSteps*2; k++ {
			s, slotOK := m.slot(start, k)
			if slotOK && s.After(after) {
				want = s.UTC()
				break
			}
		}
		if want.IsZero() {
			return
		}
		if !ok || !got.Equal(want) {
			t.Fatalf("%s %s from %s after %s: got %v (%v), want %v", m.Repeats, m.Timezone, m.StartsAt, after, got, ok, want)
		}
	})
}
