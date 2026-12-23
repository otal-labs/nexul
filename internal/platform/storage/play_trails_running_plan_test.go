package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlayTrails_RunningOnesReadNoRunThatEnded: the workspace switcher asks which runs are going, and read every run ever
// made with its whole activity.
func TestPlayTrails_RunningOnesReadNoRunThatEnded(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	for name, read := range map[string]func() error{
		"running": func() error { _, err := s.PlayTrails.ListRunningTrails(t.Context()); return err },
		"cut":     func() error { _, err := s.PlayTrails.ListCutTrails(t.Context()); return err },
	} {
		require.NoError(t, read(), name)
		query, args := st.Last()
		plan := queryPlan(t, s.db, query, args...)
		assert.Contains(t, plan, "SEARCH play_trails USING INTEGER PRIMARY KEY (rowid=?)", name+": "+plan)
		assert.Contains(t, plan, "SCAN a USING COVERING INDEX idx_play_trails_computer_active", name+": "+plan)
	}
}
