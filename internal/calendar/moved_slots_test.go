package calendar

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

// TestMovedSlot_KeepsAnOccurrenceOnItsSeries: however a series' start or timezone changes, the slot its kth occurrence
// had becomes the slot the kth has now, so a cancelled or changed one never comes back beside its stand-in.
func TestMovedSlot_KeepsAnOccurrenceOnItsSeries(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		zones := rapid.SampledFrom([]string{"UTC", "Europe/London", "America/New_York", "Australia/Lord_Howe", "Asia/Kolkata"})
		rule := rapid.SampledFrom([]Repeat{RepeatDaily, RepeatWeekly, RepeatMonthly}).Draw(t, "rule")
		series := func(label string) *Meeting {
			m := &Meeting{Timezone: zones.Draw(t, label+" zone"), Repeats: rule}
			m.StartsAt = time.Date(2027, 1, 1+rapid.IntRange(0, 365).Draw(t, label+" day"), rapid.IntRange(0, 23).Draw(t, label+" hour"), 30, 0, 0, m.location()).UTC()
			m.EndsAt = m.StartsAt.Add(30 * time.Minute)
			return m
		}
		before, after := series("before"), series("after")
		k := rapid.IntRange(0, 60).Draw(t, "occurrence")
		slot, had := before.slot(before.StartsAt.In(before.location()), k)
		want, has := after.slot(after.StartsAt.In(after.location()), k)
		if !had || !has {
			t.Skip("a month without the series' day")
		}
		got := movedSlot(before, after, slot.UTC())
		if !got.Equal(want) || !after.HasSlot(got, nil) {
			t.Fatalf("occurrence %d moved from %s to %s, the series has it at %s", k, slot, got, want.UTC())
		}
	})
}

// TestUpdate_AMovedSeriesKeepsItsCancelledOccurrence moves a London standup over the clocks going forward on 28 March.
func TestUpdate_AMovedSeriesKeepsItsCancelledOccurrence(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	require.NoError(t, err)
	local := func(day, hour int) time.Time { return time.Date(2027, 3, day, hour, 0, 0, 0, london).UTC() }
	for name, tc := range map[string]struct {
		change Change
		want   []string
	}{
		"the whole series a week later": {
			Change{Details: Details{StartsAt: ptr(local(29, 9)), EndsAt: ptr(local(29, 10))}},
			[]string{"03-29 09:00", "04-05 09:00", "04-12 09:00", "04-26 09:00"},
		},
		"it and the following ones to the afternoon": {
			Change{Details: Details{StartsAt: ptr(local(29, 14)), EndsAt: ptr(local(29, 15))}, Slot: ptr(local(29, 9)), Scope: ScopeFollowing},
			[]string{"03-22 09:00", "03-29 14:00", "04-05 14:00", "04-19 14:00", "04-26 14:00"},
		},
		"the same Mondays read in New York": {
			Change{Details: Details{Timezone: ptr("America/New_York")}},
			[]string{"03-22 09:00", "03-29 10:00", "04-05 10:00", "04-19 10:00", "04-26 10:00"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness()
			d := weeklyStandup()
			d.StartsAt, d.EndsAt, d.Timezone = ptr(local(22, 9)), ptr(local(22, 10)), ptr("Europe/London")
			m := mustCreate(t, h, d)
			_, err := h.svc.Update(as(t, "alice"), m.ID, Change{Slot: ptr(local(22+21, 9)), Scope: ScopeThis, Cancelled: ptr(true)})
			require.NoError(t, err)

			_, err = h.svc.Update(as(t, "alice"), m.ID, tc.change)
			require.NoError(t, err)

			ms, occurrences, err := h.svc.Calendar(as(t, "alice"), "ws-1", local(1, 0), local(31+27, 0))
			require.NoError(t, err)
			cancelled := map[string]bool{}
			for _, m := range ms {
				cancelled[m.ID] = m.Cancelled()
			}
			got := []string{}
			for _, o := range occurrences {
				if !cancelled[o.MeetingID] {
					got = append(got, o.StartsAt.In(london).Format("01-02 15:04"))
				}
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestUpdate_AMovedPartOfASplitSeriesStaysOffTheNext splits a weekly 10:00 at its fourth date and moves the second and third.
func TestUpdate_AMovedPartOfASplitSeriesStaysOffTheNext(t *testing.T) {
	for name, tt := range map[string]struct {
		to   string
		want []string
	}{
		"an hour earlier": {"2026-11-09T09:00:00Z", []string{"2026-11-09T09:00:00Z", "2026-11-16T09:00:00Z"}},
		"an hour later":   {"2026-11-09T11:00:00Z", []string{"2026-11-09T11:00:00Z", "2026-11-16T11:00:00Z"}},
		"a day earlier":   {"2026-11-08T10:00:00Z", []string{"2026-11-08T10:00:00Z", "2026-11-15T10:00:00Z"}},
		"ten days later":  {"2026-11-19T10:00:00Z", []string{"2026-11-19T10:00:00Z", "2026-11-26T10:00:00Z"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness()
			m := mustCreate(t, h, weeklyStandup())
			_, err := h.svc.Update(as(t, "alice"), m.ID, Change{Details: Details{Title: ptr("Sync")}, Slot: ptr(at("2026-11-23T10:00:00Z")), Scope: ScopeFollowing})
			require.NoError(t, err)

			start := at(tt.to)
			moved, err := h.svc.Update(as(t, "alice"), m.ID, Change{
				Details: Details{StartsAt: &start, EndsAt: ptr(start.Add(30 * time.Minute))}, Slot: ptr(at("2026-11-09T10:00:00Z")), Scope: ScopeFollowing,
			})
			require.NoError(t, err)

			var got []string
			for _, o := range moved.Occurrences(fixedNow, at("2027-02-01T00:00:00Z"), nil) {
				got = append(got, o.StartsAt.Format(time.RFC3339))
			}
			assert.Equal(t, tt.want, got)
		})
	}
}
