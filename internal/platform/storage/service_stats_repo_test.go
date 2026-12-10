package storage

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
)

// TestServiceStatsRepo_AddStats_WritesAMachinesMinuteInFourStatementsAtAnySize holds a machine's minute to the same four
// statements (both grains' upserts, both prunes) whether it carries 2 services or 64, and the prune to the primary key.
func TestServiceStatsRepo_AddStats_WritesAMachinesMinuteInFourStatementsAtAnySize(t *testing.T) {
	s, st := newCountedStore(t)
	ctx := context.Background()
	minute := time.Date(2026, 12, 10, 10, 7, 0, 0, time.UTC)
	stats := func(n int) []deploy.ServiceStat {
		out := make([]deploy.ServiceStat, 0, n)
		for i := range n {
			out = append(out, deploy.ServiceStat{StackID: fmt.Sprintf("stack-%d", i%8), Service: fmt.Sprintf("svc-%d", i), CPUMillicores: 250, MemoryUsed: 1 << 20, MemoryLimit: 1 << 30})
		}
		return out
	}
	for i := range 8 {
		seedStackForContainers(t, s, fmt.Sprintf("stack-%d", i))
	}
	add := func(n int, at time.Time) int64 {
		st.Reset()
		require.NoError(t, s.ServiceStats.AddStats(ctx, at, stats(n), at.Add(-24*time.Hour), at.Add(-7*24*time.Hour)))
		return st.Count()
	}

	small := add(2, minute)
	large := add(deploy.MaxStatsPerMachine, minute.Add(time.Minute))
	text, args := st.Last()

	assert.EqualValues(t, 4, small)
	assert.Equal(t, small, large, "a machine's minute costs the same statements however many services it carries")
	var minutes, slots int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM service_stats WHERE grain = 60`).Scan(&minutes))
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM service_stats WHERE grain = 900`).Scan(&slots))
	assert.Equal(t, 2+deploy.MaxStatsPerMachine, minutes, "one row a service a minute")
	assert.Equal(t, deploy.MaxStatsPerMachine, slots, "both minutes fold into the same 15-minute slot")

	require.Contains(t, text, "DELETE FROM service_stats")
	rows, err := s.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+text, args...)
	require.NoError(t, err)
	var plan []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	assert.Contains(t, strings.Join(plan, "\n"), "SEARCH service_stats USING PRIMARY KEY (stack_id=? AND grain=? AND minute<?)")
}

// TestServiceStatsRepo_AddStats_KeepsEachMeasuresWorstMinuteInItsSlotAndPrunesOnlyItsStacks folds two minutes into one
// slot, and drops what aged out of the written stacks while another stack's old rows wait for its own write.
func TestServiceStatsRepo_AddStats_KeepsEachMeasuresWorstMinuteInItsSlotAndPrunesOnlyItsStacks(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()
	seedStackForContainers(t, s, "stack-1")
	seedStackForContainers(t, s, "stack-2")
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	write := func(stackID string, minute time.Time, cpu, mem int64) {
		stat := deploy.ServiceStat{StackID: stackID, Service: "web", CPUMillicores: cpu, MemoryUsed: mem, MemoryLimit: 100}
		require.NoError(t, s.ServiceStats.AddStats(ctx, minute, []deploy.ServiceStat{stat}, minute.Add(-24*time.Hour), minute.Add(-7*24*time.Hour)))
	}
	write("stack-1", at, 900, 10)
	write("stack-2", at, 1, 1)
	write("stack-1", at.Add(time.Minute), 100, 70)

	slots, err := s.ServiceStats.Stats(ctx, "stack-1", deploy.StatsSlot, at)
	require.NoError(t, err)
	require.Len(t, slots, 1)
	assert.EqualValues(t, 900, slots[0].CPUMillicores, "the slot keeps the busiest minute's CPU")
	assert.EqualValues(t, 70, slots[0].MemoryUsed, "and the fullest minute's memory, from another minute")

	write("stack-1", at.Add(25*time.Hour), 5, 5)
	minutes, err := s.ServiceStats.Stats(ctx, "stack-1", deploy.StatsMinute, at)
	require.NoError(t, err)
	assert.Len(t, minutes, 1, "minutes older than a day are gone")
	other, err := s.ServiceStats.Stats(ctx, "stack-2", deploy.StatsMinute, at)
	require.NoError(t, err)
	assert.Len(t, other, 1, "a stack with no write this minute keeps its rows until its own")
}
