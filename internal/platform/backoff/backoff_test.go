package backoff

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestBackoff_Delay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		b       Backoff
		attempt int
		want    time.Duration
	}{
		{"the first failure waits the base", Backoff{Base: 10 * time.Millisecond, Max: time.Hour}, 0, 10 * time.Millisecond},
		{"each next one twice as long", Backoff{Base: 10 * time.Millisecond, Max: time.Hour}, 2, 40 * time.Millisecond},
		{"at most the limit", Backoff{Base: 100 * time.Millisecond, Max: 30 * time.Second}, 10, 30 * time.Second},
		{"a high attempt does not overflow", Backoff{Base: 100 * time.Millisecond, Max: 30 * time.Second}, 1 << 20, 30 * time.Second},
		{"no base is no wait", Backoff{Max: time.Second}, 3, 0},
		{"a wait too short to halve", Backoff{Base: 1, Max: 1}, 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for range 50 {
				got := tt.b.Delay(tt.attempt)
				assert.GreaterOrEqual(t, got, tt.want)
				assert.LessOrEqual(t, got, tt.want+tt.want/2)
			}
			tt.b.Exact = true
			assert.Equal(t, tt.want, tt.b.Delay(tt.attempt))
		})
	}
}

func TestBackoff_Wait_ACancelledContextWinsOverALongDelay(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	synctest.Test(t, func(t *testing.T) {
		assert.False(t, Backoff{Base: time.Hour, Max: time.Hour}.Wait(ctx, 0))
	})
}
