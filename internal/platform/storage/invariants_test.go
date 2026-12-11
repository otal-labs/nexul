package storage

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// NEXUL_INVARIANTS_DB names a database to report on: counts per invariant only, never row content.
func TestCheckInvariants_OnDatabase(t *testing.T) {
	path := os.Getenv("NEXUL_INVARIANTS_DB")
	if path == "" {
		t.Skip("NEXUL_INVARIANTS_DB is not set")
	}
	db, err := OpenReadOnly(path)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	for _, inv := range Invariants() {
		start := time.Now()
		v, err := checkInvariant(ctx, db, inv)
		require.NoError(t, err, inv.Name)
		t.Logf("%-40s %6d rows  %v", inv.Name, v.Count, time.Since(start).Round(time.Millisecond))
	}
	start := time.Now()
	got, err := CheckInvariants(ctx, db, false)
	require.NoError(t, err)
	t.Logf("all %d invariants in %v, %d failing", len(Invariants())+2, time.Since(start).Round(time.Millisecond), len(got))
	for _, v := range got {
		t.Logf("FAIL %s %d", v.Name, v.Count)
	}
}

func TestCheckInvariants_FreshDatabasePasses(t *testing.T) {
	t.Parallel()
	got, err := CheckInvariants(context.Background(), newTestDB(t), true)
	require.NoError(t, err)
	require.Empty(t, got)
}
