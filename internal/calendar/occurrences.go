package calendar

import (
	"time"
)

// maxSteps bounds one expansion, so a daily series far in the past never loops for long.
const maxSteps = 5000

// location is the meeting's timezone, UTC when it no longer loads.
func (m *Meeting) location() *time.Location {
	loc, err := time.LoadLocation(m.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// slot is the series' kth start, stepped in its own timezone so it keeps its wall-clock time; ok is false for a month
// without the series' day.
func (m *Meeting) slot(start time.Time, k int) (time.Time, bool) {
	switch m.Repeats {
	case RepeatDaily:
		return start.AddDate(0, 0, k), true
	case RepeatWeekly:
		return start.AddDate(0, 0, 7*k), true
	case RepeatMonthly:
		s := start.AddDate(0, k, 0)
		return s, s.Day() == start.Day()
	}
	return start, k == 0
}

// firstStep is a step at or before the first slot that can end after from, skipping a long past without walking it.
func (m *Meeting) firstStep(from time.Time) int {
	behind := from.Sub(m.EndsAt)
	if behind <= 0 {
		return 0
	}
	var k int
	switch m.Repeats {
	case RepeatDaily:
		k = int(behind / (24 * time.Hour))
	case RepeatWeekly:
		k = int(behind / (7 * 24 * time.Hour))
	case RepeatMonthly:
		k = int(behind / (31 * 24 * time.Hour))
	}
	return max(k-1, 0)
}

// Occurrences are the times m takes place that overlap [from, to), in order, leaving out the slots replaced holds;
// a zero to stops after the first.
func (m *Meeting) Occurrences(from, to time.Time, replaced map[int64]bool) []Occurrence {
	length := m.EndsAt.Sub(m.StartsAt)
	start := m.StartsAt.In(m.location())
	var out []Occurrence
	for k, steps := m.firstStep(from), 0; steps < maxSteps; k, steps = k+1, steps+1 {
		s, ok := m.slot(start, k)
		if !to.IsZero() && !s.Before(to) {
			break
		}
		if m.RepeatUntil != nil && s.After(*m.RepeatUntil) {
			break
		}
		if !m.Repeating() && k > 0 {
			break
		}
		if !ok || replaced[s.Unix()] || !s.Add(length).After(from) {
			continue
		}
		out = append(out, Occurrence{MeetingID: m.ID, Slot: s.UTC(), StartsAt: s.UTC(), EndsAt: s.Add(length).UTC()})
		if to.IsZero() {
			break
		}
	}
	return out
}

// HasSlot says the series puts an occurrence at slot.
func (m *Meeting) HasSlot(slot time.Time, replaced map[int64]bool) bool {
	got := m.Occurrences(slot, slot.Add(time.Second), replaced)
	return len(got) == 1 && got[0].Slot.Equal(slot)
}

// movedSlot is where the occurrence the series before had at slot sits once the series reads as after: the same one
// counted from the start, or under a new repeat rule as many days later at the changed time of day.
func movedSlot(before, after *Meeting, slot time.Time) time.Time {
	from, to := before.StartsAt.In(before.location()), after.StartsAt.In(after.location())
	if before.Repeats == after.Repeats {
		if k, ok := before.stepAt(slot); ok {
			if moved, ok := after.slot(to, k); ok {
				return moved.UTC()
			}
		}
	}
	// shortcut: a new repeat rule can leave the result off its slots, beside the series; match it to the nearest new slot if that is ever missed.
	at := slot.In(before.location())
	days := int(utcDate(to).Sub(utcDate(from)) / (24 * time.Hour))
	return time.Date(at.Year(), at.Month(), at.Day()+days, at.Hour()+to.Hour()-from.Hour(), at.Minute()+to.Minute()-from.Minute(),
		at.Second()+to.Second()-from.Second(), 0, after.location()).UTC()
}

// movedEnd is where after's repeats end when the change named no end. One cut a second before the slot another series goes on
// from moves along with that slot, or a part moved earlier would take place once more, beside the series after it.
func movedEnd(before, after *Meeting) *time.Time {
	if before.RepeatUntil == nil || before.Repeats != after.Repeats {
		return after.RepeatUntil
	}
	k, ok := before.stepAt(before.RepeatUntil.Add(time.Second))
	if !ok {
		return after.RepeatUntil
	}
	next, ok := after.slot(after.StartsAt.In(after.location()), k)
	if !ok {
		return after.RepeatUntil
	}
	return new(next.Add(-time.Second).UTC())
}

func utcDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// stepAt is which occurrence, counted from the start, the series puts at slot.
func (m *Meeting) stepAt(slot time.Time) (int, bool) {
	start := m.StartsAt.In(m.location())
	for k, steps := m.firstStep(slot), 0; steps < maxSteps; k, steps = k+1, steps+1 {
		s, ok := m.slot(start, k)
		if s.After(slot) {
			return 0, false
		}
		if ok && s.Equal(slot) {
			return k, true
		}
	}
	return 0, false
}

// planReminder sets when m's next reminder goes: before the first occurrence that starts after after, or none for a
// cancelled meeting or one with nothing left to remind of.
func (m *Meeting) planReminder(after time.Time, replaced map[int64]bool) {
	m.NextRemindAt, m.NextOccurrence = nil, nil
	if m.Cancelled() {
		return
	}
	// An occurrence ending after after plus its length is one starting after after.
	next := m.Occurrences(after.Add(m.EndsAt.Sub(m.StartsAt)), time.Time{}, replaced)
	if len(next) == 0 {
		return
	}
	at := next[0].StartsAt.Add(-time.Duration(m.RemindMinutes) * time.Minute)
	slot := next[0].Slot
	m.NextRemindAt, m.NextOccurrence = &at, &slot
}

// replanReminder plans m's next reminder after a change of before. While the first occurrence stays where it was, it goes
// on after the last one people were reminded of.
func (m *Meeting) replanReminder(before *Meeting, now time.Time, replaced map[int64]bool) {
	if before.StartsAt.Equal(m.StartsAt) && !before.Cancelled() {
		now = before.remindedTo(now, replaced)
	}
	m.planReminder(now, replaced)
}

// remindedTo is the start of the last occurrence ahead that people were reminded of, or now without one.
func (m *Meeting) remindedTo(now time.Time, replaced map[int64]bool) time.Time {
	end := m.NextOccurrence
	if end == nil {
		end = m.lastEnd()
	}
	if end == nil {
		return now
	}
	for _, o := range m.Occurrences(now, *end, replaced) {
		if o.StartsAt.After(now) {
			now = o.StartsAt
		}
	}
	return now
}

// lastEnd is just after the last start m can have, nil for a series without an end.
func (m *Meeting) lastEnd() *time.Time {
	if !m.Repeating() {
		return new(m.StartsAt.Add(time.Second))
	}
	if m.RepeatUntil == nil {
		return nil
	}
	return new(m.RepeatUntil.Add(time.Second))
}

// dueReminderAt is when a ticket's developer hears of its due date: 09:00 the day before, in their own timezone.
func dueReminderAt(dueOn, timezone string) (remind, dueEnd time.Time, ok bool) {
	loc, err := time.LoadLocation(timezone)
	if err != nil || timezone == "" {
		loc = time.UTC
	}
	day, err := time.Parse(time.DateOnly, dueOn)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	y, m, d := day.Date()
	return time.Date(y, m, d-1, 9, 0, 0, 0, loc), time.Date(y, m, d+1, 0, 0, 0, 0, loc), true
}
