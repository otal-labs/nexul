// Package cron reads five-field cron expressions and finds their next time in a zone (ADR 0179), for the schedules of auto
// plays and of a stack's jobs.
package cron

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Spec is a parsed five-field cron expression: each field the set of values it allows.
type Spec struct {
	minute, hour, dom, month, dow uint64
	// domAny and dowAny are true for a "*" field: standard cron ORs the two day fields only when both are restricted.
	domAny, dowAny bool
}

type field struct {
	name     string
	min, max int
	names    []string
}

var fields = [5]field{
	{name: "minute", min: 0, max: 59},
	{name: "hour", min: 0, max: 23},
	{name: "day of month", min: 1, max: 31},
	{name: "month", min: 1, max: 12, names: []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}},
	{name: "day of week", min: 0, max: 7, names: []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}},
}

// everyHour is the hour field of a schedule for every hour of the day.
const everyHour = 1<<24 - 1

// Parse reads "minute hour day-of-month month day-of-week", each field *, a value, a range, a step, or a list.
func Parse(expr string) (Spec, error) {
	parts := strings.Fields(expr)
	if len(parts) != 5 {
		return Spec{}, fmt.Errorf("%w: a schedule has five fields, minute hour day-of-month month day-of-week, such as 0 23 * * *", apperrs.ErrInvalid)
	}
	var sets [5]uint64
	for i, part := range parts {
		set, err := fields[i].parse(part)
		if err != nil {
			return Spec{}, err
		}
		sets[i] = set
	}
	if sets[4]&(1<<7) != 0 {
		sets[4] = sets[4]&^(1<<7) | 1
	}
	spec := Spec{minute: sets[0], hour: sets[1], dom: sets[2], month: sets[3], dow: sets[4], domAny: parts[2] == "*", dowAny: parts[4] == "*"}
	if spec.Next(anyDay).IsZero() {
		return Spec{}, fmt.Errorf("%w: schedule %q never fires", apperrs.ErrInvalid, expr)
	}
	return spec, nil
}

// CheckSaved refuses to save a value with a step of 1, such as "5/1", which looks like every hour from 5 and runs at 5
// alone. One already stored as expr may be saved again, so the rest of what it belongs to can still be changed.
func CheckSaved(expr, stored string) error {
	parts := strings.Fields(expr)
	if len(parts) != len(fields) || slices.Equal(parts, strings.Fields(stored)) {
		return nil
	}
	for i, part := range parts {
		for item := range strings.SplitSeq(part, ",") {
			value, step, _ := strings.Cut(item, "/")
			if n, err := strconv.Atoi(step); err != nil || n != 1 || value == "*" || strings.Contains(value, "-") {
				continue
			}
			return fmt.Errorf("%w: %s %q runs at %s alone; write %s for that, or %s-%d for every one from %s on",
				apperrs.ErrInvalid, fields[i].name, item, value, value, value, fields[i].max, value)
		}
	}
	return nil
}

// anyDay is where a spec's own times are walked from, whatever day it is read on.
var anyDay = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// AtMostHourly reports whether the spec leaves an hour or more between its times, over a year of them.
func (c Spec) AtMostHourly() bool {
	from := c.Next(anyDay)
	for range 400 {
		next := c.Next(from)
		if next.IsZero() {
			return true
		}
		if next.Sub(from) < time.Hour {
			return false
		}
		from = next
	}
	return true
}

func (f field) parse(part string) (uint64, error) {
	var set uint64
	for item := range strings.SplitSeq(part, ",") {
		bits, err := f.parseItem(item)
		if err != nil {
			return 0, err
		}
		set |= bits
	}
	return set, nil
}

func (f field) parseItem(item string) (uint64, error) {
	span, step := item, 1
	if before, after, ok := strings.Cut(item, "/"); ok {
		n, err := strconv.Atoi(after)
		if err != nil || n < 1 {
			return 0, fmt.Errorf("%w: %s step %q must be a whole number above 0", apperrs.ErrInvalid, f.name, after)
		}
		span, step = before, n
	}
	lo, hi, err := f.parseSpan(span, step > 1)
	if err != nil {
		return 0, err
	}
	var bits uint64
	for v := lo; v <= hi; v += step {
		bits |= 1 << v
	}
	return bits, nil
}

// parseSpan reads *, a value, or a range; a single value with a step above 1 runs to the field's end, as "5/15" does in
// cron, but "5/1" is 5 alone, as schedules stored before CheckSaved refused it have always run.
func (f field) parseSpan(span string, stepped bool) (int, int, error) {
	if span == "*" {
		return f.min, f.max, nil
	}
	if a, b, ok := strings.Cut(span, "-"); ok {
		lo, err := f.value(a)
		if err != nil {
			return 0, 0, err
		}
		hi, err := f.value(b)
		if err != nil {
			return 0, 0, err
		}
		if lo > hi {
			return 0, 0, fmt.Errorf("%w: %s range %q runs backwards", apperrs.ErrInvalid, f.name, span)
		}
		return lo, hi, nil
	}
	v, err := f.value(span)
	if err != nil {
		return 0, 0, err
	}
	if stepped {
		return v, f.max, nil
	}
	return v, v, nil
}

func (f field) value(s string) (int, error) {
	for i, name := range f.names {
		if strings.EqualFold(s, name) {
			return i + f.min, nil
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < f.min || v > f.max {
		return 0, fmt.Errorf("%w: %s %q must be %d to %d", apperrs.ErrInvalid, f.name, s, f.min, f.max)
	}
	return v, nil
}

func (c Spec) dayMatches(t time.Time) bool {
	dom, dow := c.dom&(1<<t.Day()) != 0, c.dow&(1<<int(t.Weekday())) != 0
	if c.domAny || c.dowAny {
		return dom && dow
	}
	return dom || dow
}

// Next is the first time after from that the spec allows, read in from's location; zero when none in five years. A time
// clocks going back show twice counts the first time only (ADR 0179).
func (c Spec) Next(from time.Time) time.Time {
	loc := from.Location()
	t := from.Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		if c.month&(1<<int(t.Month())) == 0 {
			t = stepTo(t, time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc))
			continue
		}
		if !c.dayMatches(t) {
			t = stepTo(t, time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc))
			continue
		}
		if c.hour&(1<<t.Hour()) == 0 {
			t = stepTo(t, time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc))
			continue
		}
		if c.minute&(1<<t.Minute()) == 0 || c.ranBefore(t) {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

// ranBefore is t showing a time its day already had, unless the schedule is for every hour and an hour has passed since.
func (c Spec) ranBefore(t time.Time) bool {
	ago := repeats(t)
	return ago > 0 && (c.hour != everyHour || ago < time.Hour)
}

// repeats is how long before t its zone's clocks showed the same date and time, zero when they had not.
func repeats(t time.Time) time.Duration {
	since, _ := t.ZoneBounds()
	if since.IsZero() {
		return 0
	}
	_, offset := t.Zone()
	_, before := since.Add(-time.Second).Zone()
	ago := time.Duration(before-offset) * time.Second
	if ago <= 0 || !t.Add(-ago).Before(since) {
		return 0
	}
	return ago
}

// stepTo is to, or its first showing when clocks going back show it twice. A to inside a spring gap may read back at or
// before t: then a minute step crosses the gap.
func stepTo(t, to time.Time) time.Time {
	if first := to.Add(-repeats(to)); first.After(t) {
		return first
	}
	if to.After(t) {
		return to
	}
	return t.Add(time.Minute)
}
