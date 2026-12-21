package tickets_test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Two people link two tickets as blocking each other at the same moment: one of the two must be refused, or neither
// ticket can ever start.
func TestAddBlocker_OppositeLinksAtOnce_NeverBothLand(t *testing.T) {
	m := newMerges(t)
	cycles := 0
	for range 40 {
		a, b := m.ticket(t, "a"), m.ticket(t, "b")
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for j, pair := range [][2]string{{a.ID, b.ID}, {b.ID, a.ID}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[j] = m.svc.AddBlocker(person(), pair[0], pair[1])
			}()
		}
		close(start)
		wg.Wait()
		if errs[0] == nil && errs[1] == nil {
			cycles++
		}
	}
	assert.Zero(t, cycles, "rounds where a and b ended up blocking each other")
}
