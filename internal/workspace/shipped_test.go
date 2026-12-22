package workspace

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestShippedWindowOf_RefusesWhatItCannotRead(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct{ name, since, until string }{
		{"a since that is no date", "last week", ""},
		{"an until that is no date", "", "12/07/2026"},
		{"since after until", "2026-12-08", "2026-12-01"},
		{"since equal to until", "2026-12-01", "2026-12-01"},
		{"more than 92 days", "2026-01-01", "2026-12-01"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ShippedWindowOf(tt.since, tt.until, now)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
}

func TestShippedWindowOf_DefaultsToTheWeekBeforeUntil(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	w, err := ShippedWindowOf("", "", now)
	require.NoError(t, err)
	assert.Equal(t, ShippedWindow{Since: now.AddDate(0, 0, -7), Until: now}, w)

	w, err = ShippedWindowOf("", "2026-12-07T09:00:00+01:00", now)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC), w.Since, "a time with an offset is read in UTC")
}

func TestWeekEnd_IsTheLastMondayMidnightInTheReadersZone(t *testing.T) {
	wed := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), weekEnd(wed, "").UTC())
	assert.Equal(t, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), weekEnd(wed, "Not/AZone").UTC(), "an unknown zone reads as UTC")
	mondayInTokyo := time.Date(2026, 12, 6, 16, 0, 0, 0, time.UTC)
	assert.Equal(t, time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC), weekEnd(mondayInTokyo, "Asia/Tokyo").UTC(), "Monday 01:00 in Tokyo is already the new week")
}

// Someone moves between two timezones at any hour: each digest starts exactly where the last one ended, so nothing that
// shipped is counted twice or in none.
func TestShippedWeek_AcrossATimezoneMove_LeavesNoGapAndNoOverlap(t *testing.T) {
	zone := rapid.SampledFrom([]string{"UTC", "Asia/Tokyo", "Asia/Kathmandu", "Europe/Copenhagen", "America/Santiago", "America/Los_Angeles", "Pacific/Kiritimati", "Pacific/Pago_Pago"})
	rapid.Check(t, func(t *rapid.T) {
		from, to := zone.Draw(t, "from"), zone.Draw(t, "to")
		start := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC).AddDate(0, 0, rapid.IntRange(0, 364).Draw(t, "day"))
		moved := start.Add(time.Duration(rapid.IntRange(0, 7*24).Draw(t, "hours until the move")) * time.Hour)
		sent, filed := weekEnd(start, from), 0
		for now := start; now.Before(start.AddDate(0, 0, 28)); now = now.Add(time.Hour) {
			in := from
			if !now.Before(moved) {
				in = to
			}
			w, due := shippedWeek(weekEnd(now, in), sent)
			if !due {
				continue
			}
			require.Truef(t, w.Since.Equal(sent), "filed through %s, the next starts at %s", sent.UTC(), w.Since)
			sent, filed = w.Until, filed+1
		}
		require.GreaterOrEqual(t, filed, 3, "a digest every week")
	})
}

func TestShippedWeek_BehindByWeeks_FilesTheLatestAlone(t *testing.T) {
	end := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	for _, sent := range []time.Time{{}, end.AddDate(0, 0, -14)} {
		w, due := shippedWeek(end, sent)
		require.True(t, due)
		assert.Equal(t, end.AddDate(0, 0, -7), w.Since)
	}
}
