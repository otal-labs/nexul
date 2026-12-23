package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRunQueue_APassReadsNothingThatIsNotItsOwn: the queue asks these on every pass, so none may walk every parent link
// or every run ever queued.
func TestRunQueue_APassReadsNothingThatIsNotItsOwn(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	for name, tt := range map[string]struct {
		read func() error
		uses string
	}{
		"the goal pieces due": {
			func() error { _, err := s.Goals.Due(t.Context()); return err },
			"SEARCH l USING INDEX idx_ticket_links_to (target_id=? AND kind=?)",
		},
		"a sweep still busy": {
			func() error { _, err := s.PlayQueue.SweepBusy(t.Context(), "sw-1"); return err },
			"SEARCH q USING INDEX idx_play_queue_sweep (sweep_id=?)",
		},
		"a sweep's runs": {
			func() error { _, err := s.PlayQueue.ListQueueBySweep(t.Context(), "sw-1"); return err },
			"SEARCH play_queue USING INDEX idx_play_queue_sweep (sweep_id=?)",
		},
		"a lock held": {
			func() error { _, err := s.PlayQueue.LockHeld(t.Context(), "staging", "q-1"); return err },
			"SEARCH q USING INDEX idx_play_queue_lock (lock_key=? AND status=?)",
		},
	} {
		require.NoError(t, tt.read(), name)
		query, args := st.Last()
		plan := queryPlan(t, s.db, query, args...)
		assert.Contains(t, plan, tt.uses, name+": "+plan)
	}
}
