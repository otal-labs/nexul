package chat

import (
	"math/rand/v2"
	"testing"
	"time"
)

// TestNextAfter_IsTheFirstSlotAfterTheTimeWhateverThePast walks every slot from the start, which the repeat's skip over
// a long past must never step past, across zones with daylight saving and months that lack the start's day.
func TestNextAfter_IsTheFirstSlotAfterTheTimeWhateverThePast(t *testing.T) {
	rng := rand.New(rand.NewPCG(21, 34))
	zones := []string{"UTC", "Europe/London", "America/New_York", "Pacific/Auckland", "Asia/Kolkata", "Nowhere/Land"}
	repeats := []Repeat{RepeatDaily, RepeatWeekly, RepeatMonthly}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for range 600 {
		m := &ScheduledMessage{
			StartsAt: base.Add(time.Duration(rng.IntN(60*24*30)) * time.Hour).Add(time.Duration(rng.IntN(60)) * time.Minute),
			Repeats:  repeats[rng.IntN(len(repeats))],
			Timezone: zones[rng.IntN(len(zones))],
		}
		after := m.StartsAt.Add(time.Duration(rng.IntN(24*365*5)-24*30) * time.Hour)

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
			continue
		}
		if !ok || !got.Equal(want) {
			t.Fatalf("%s %s from %s after %s: got %v (%v), want %v", m.Repeats, m.Timezone, m.StartsAt, after, got, ok, want)
		}
	}
}

func TestNextAfter_AMonthlyOnThe31stSkipsMonthsWithoutIt(t *testing.T) {
	m := &ScheduledMessage{StartsAt: time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC), Repeats: RepeatMonthly, Timezone: "UTC"}
	got, ok := m.NextAfter(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if want := time.Date(2026, 3, 31, 9, 0, 0, 0, time.UTC); !ok || !got.Equal(want) {
		t.Fatalf("got %v (%v), want %v", got, ok, want)
	}
}
