package logging

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// A flood writes one line, and the next line a second later says how many were left out in between.
func TestOccasional_WritesOnceASecondWithTheCountItLeftOut(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	o := Occasional{now: func() time.Time { return now }}
	var written []int
	for range 50 {
		o.Do(func(suppressed int) { written = append(written, suppressed) })
	}
	assert.Equal(t, []int{0}, written)

	now = now.Add(time.Second)
	o.Do(func(suppressed int) { written = append(written, suppressed) })
	assert.Equal(t, []int{0, 49}, written)
}
