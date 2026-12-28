package cron

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestParse_RefusesWhatCannotFire(t *testing.T) {
	for _, expr := range []string{
		"", "0 23 * *", "60 23 * * *", "0 24 * * *", "0 23 0 * *", "0 23 * 13 *", "0 23 * * 8", "x 23 * * *",
		"0 5-1 * * *", "0 */0 * * *", "0 0 30 2 *",
	} {
		_, err := Parse(expr)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid), "%q is refused", expr)
	}
}

// "5/1" looks like every hour from 5 and has always run at 5 alone, so a new one is refused with what to write instead,
// and one stored before goes on running and may be saved again.
func TestCheckSaved_AValueWithAStepOfOne(t *testing.T) {
	for expr, want := range map[string]string{
		"0 5/1 * * *":       `hour "5/1" runs at 5 alone; write 5 for that, or 5-23 for every one from 5 on`,
		"0 1,5/01 * * *":    `hour "5/01"`,
		"0 0 1 jan/1 *":     "write jan for that, or jan-12",
		"0 */1 * * *":       "",
		"0 5-9/1 * * *":     "",
		"0 5/2 * * *":       "",
		"0 5,6 * * mon-fri": "",
	} {
		err := CheckSaved(expr, "0 5 * * *")
		if want == "" {
			assert.NoError(t, err, expr)
			continue
		}
		require.ErrorIs(t, err, apperrs.ErrInvalid, expr)
		assert.ErrorContains(t, err, want)
	}

	stored := "0 5/1 * * *"
	require.NoError(t, CheckSaved(" 0  5/1 * * *", stored))
	spec, err := Parse(stored)
	require.NoError(t, err)
	at := time.Date(2026, 11, 8, 5, 0, 0, 0, time.UTC)
	assert.Equal(t, at.AddDate(0, 0, 1), spec.Next(at))
}

func TestAtMostHourly_IsWhetherAnHourLiesBetweenEveryTwoTimes(t *testing.T) {
	for expr, want := range map[string]bool{"0 * * * *": true, "0 23 * * *": true, "*/30 * * * *": false, "* 23 * * *": false, "* * * * *": false} {
		spec, err := Parse(expr)
		require.NoError(t, err, expr)
		assert.Equal(t, want, spec.AtMostHourly(), expr)
	}
}

func TestCronNext(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	require.NoError(t, err)
	kolkata, err := time.LoadLocation("Asia/Kolkata")
	require.NoError(t, err)
	newYork, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	santiago, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)
	asuncion, err := time.LoadLocation("America/Asuncion")
	require.NoError(t, err)
	lordHowe, err := time.LoadLocation("Australia/Lord_Howe")
	require.NoError(t, err)
	backInLondon := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)   // 01:00 the first time; clocks go back an hour later
	backInLordHowe := time.Date(2026, 4, 4, 14, 30, 0, 0, time.UTC) // 01:30 the first time; clocks go back 30 minutes at 02:00
	tests := []struct {
		name string
		expr string
		from time.Time
		want time.Time
	}{
		{"later today", "0 23 * * *", time.Date(2026, 11, 8, 22, 59, 30, 0, london), time.Date(2026, 11, 8, 23, 0, 0, 0, london)},
		{"at the minute is the next day", "0 23 * * *", time.Date(2026, 11, 8, 23, 0, 0, 0, london), time.Date(2026, 11, 9, 23, 0, 0, 0, london)},
		{"weekdays skip the weekend", "30 22 * * mon-fri", time.Date(2026, 11, 6, 23, 0, 0, 0, london), time.Date(2026, 11, 9, 22, 30, 0, 0, london)},
		{"sunday as 7", "0 9 * * 7", time.Date(2026, 11, 8, 10, 0, 0, 0, london), time.Date(2026, 11, 15, 9, 0, 0, 0, london)},
		{"both day fields restricted is either", "0 6 1 * 1", time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC)},
		{"a list and a stepped hour", "15 1,*/12 * * *", time.Date(2026, 11, 8, 1, 20, 0, 0, time.UTC), time.Date(2026, 11, 8, 12, 15, 0, 0, time.UTC)},
		{"next month by name", "0 0 1 jan *", time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"a half-hour zone keeps its hours", "0 23 * * *", time.Date(2026, 11, 8, 21, 10, 0, 0, kolkata), time.Date(2026, 11, 8, 23, 0, 0, 0, kolkata)},
		{"a skipped spring hour waits a day", "30 1 * * *", time.Date(2026, 3, 29, 0, 0, 0, 0, london), time.Date(2026, 3, 30, 1, 30, 0, 0, london)},
		{"an hour inside the spring gap moves on to the first one after it", "0 2-4 * * *", time.Date(2027, 3, 14, 0, 30, 0, 0, newYork), time.Date(2027, 3, 14, 3, 0, 0, 0, newYork)},
		{"a day step into a midnight gap crosses it", "0 12 * * 0", time.Date(2027, 9, 4, 10, 0, 0, 0, santiago), time.Date(2027, 9, 5, 12, 0, 0, 0, santiago)},
		{"a month step into a midnight gap crosses it", "0 12 * oct *", time.Date(2023, 9, 15, 10, 0, 0, 0, asuncion), time.Date(2023, 10, 1, 12, 0, 0, 0, asuncion)},
		{"a time clocks going back show twice runs the first time", "0 1 * * *", backInLondon.Add(-2 * time.Minute).In(london), backInLondon},
		{"and not the second time", "0 1 * * *", backInLondon.In(london), time.Date(2026, 10, 26, 1, 0, 0, 0, london)},
		{"a schedule for every hour runs in both", "0 * * * *", backInLondon.In(london), backInLondon.Add(time.Hour)},
		{"but never twice within the hour", "30 * * * *", backInLordHowe.In(lordHowe), backInLordHowe.Add(90 * time.Minute)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := Parse(tt.expr)
			require.NoError(t, err)
			next := nextWithin(t, spec, tt.from)
			assert.True(t, tt.want.Equal(next), "want %s, got %s", tt.want, next)
		})
	}
}

// nextWithin is spec.next, failing instead of stalling the suite on a step that reads back at or before where it started.
// It takes the test itself, not rapid's: shrinking a hang would leave one more goroutine spinning for every try.
func nextWithin(t *testing.T, spec Spec, from time.Time) time.Time {
	t.Helper()
	got := make(chan time.Time, 1)
	go func() { got <- spec.Next(from) }()
	select {
	case next := <-got:
		return next
	case <-time.After(5 * time.Second):
		t.Fatalf("next(%+v, %s) never returned", spec, from)
	}
	return time.Time{}
}
