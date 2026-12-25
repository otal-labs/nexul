package turns

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTurns_OfOneIDComeOneAtATimeAndAreForgotten(t *testing.T) {
	t.Parallel()
	var turns Turns
	var wg sync.WaitGroup
	taken := make([]int, 5)
	for i := range 2000 {
		wg.Go(func() {
			// Unsafe but for the turn, which -race checks.
			at := i % len(taken)
			defer turns.Take(fmt.Sprint(at))()
			taken[at]++
		})
	}
	wg.Wait()
	assert.Equal(t, []int{400, 400, 400, 400, 400}, taken)
	assert.Empty(t, turns.byID, "every id ever asked for was held until the server stopped")
}
