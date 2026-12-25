package wake

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSleep_EndsByTheWallClock_WhenTheMachineWasSuspendedOrItsClockSetForward(t *testing.T) {
	tests := []struct {
		name string
		// jump is how far the wall clock leaps, half an hour into a wait of two hours.
		jump, want time.Duration
	}{
		{"no leap", 0, 2 * time.Hour},
		{"past the deadline", 8 * time.Hour, 30*time.Minute + clockCheck},
		{"short of the deadline", time.Hour, time.Hour},
		{"set back", -5 * time.Hour, 2 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				wall := func() time.Time {
					if time.Since(began) > 30*time.Minute {
						return time.Now().Add(tt.jump)
					}
					return time.Now()
				}
				assert.True(t, sleep(t.Context(), 2*time.Hour, nil, wall))
				assert.Equal(t, tt.want, time.Since(began))
			})
		})
	}
}
