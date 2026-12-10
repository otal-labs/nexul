package workspace

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
