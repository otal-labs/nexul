package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/crashintake"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestMigration0199_AnUpgradedStackStartsUntrackedAndATurnedOffDSNNeverComesBack upgrades a database holding a stack:
// it has no DSN, and one turned off and on again gets a new number, so the old DSN stays dead.
func TestMigration0199_AnUpgradedStackStartsUntrackedAndATurnedOffDSNNeverComesBack(t *testing.T) {
	db := migrateBefore(t, "0199")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-1', 'web', 'web', 'm1', 'run', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0199 and every later migration apply on top, as an upgrade would")

	repo := New(db, []byte("0123456789abcdef0123456789abcdef")).ErrorGroups
	ctx := t.Context()
	_, err = repo.StackDSN(ctx, "s-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	first := crashintake.DSN{StackID: "s-1", PublicKey: "k1", CreatedAt: time.Unix(1, 0)}
	require.NoError(t, repo.CreateDSN(ctx, &first))
	require.NoError(t, repo.DeleteDSN(ctx, "s-1"))
	second := crashintake.DSN{StackID: "s-1", PublicKey: "k2", CreatedAt: time.Unix(2, 0)}
	require.NoError(t, repo.CreateDSN(ctx, &second))

	assert.Greater(t, second.Number, first.Number)
	_, err = repo.DSN(ctx, first.Number)
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestErrorGroupsRepo_AStackKeepsAtMostItsCapAndTheSweepDeletesStaleGroups bounds the table: past the cap a new group is
// refused while repeats still count, and the retention sweep deletes only groups unseen since its cutoff.
func TestErrorGroupsRepo_AStackKeepsAtMostItsCapAndTheSweepDeletesStaleGroups(t *testing.T) {
	db := migrateBefore(t, "0199")
	_, err := db.Exec(`INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-1', 'web', 'web', 'm1', 'run', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))
	store := New(db, []byte("0123456789abcdef0123456789abcdef"))
	repo := store.ErrorGroups
	ctx := t.Context()
	group := func(id, fingerprint string, seen time.Time) *crashintake.Group {
		return &crashintake.Group{ID: id, StackID: "s-1", Fingerprint: fingerprint, Title: fingerprint, Level: "error", FirstSeen: seen, LastSeen: seen, NotedAt: seen}
	}
	rows := func() int {
		var n int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM error_groups`).Scan(&n))
		return n
	}
	old, cutoff, now := time.Unix(1_000, 0), time.Unix(2_000, 0), time.Unix(3_000, 0)

	created, err := repo.Record(ctx, group("g-old", "old", old), true, old, 3)
	require.NoError(t, err)
	require.True(t, created)
	for _, fp := range []string{"a", "b"} {
		created, err = repo.Record(ctx, group("g-"+fp, fp, now), true, cutoff, 3)
		require.NoError(t, err)
		require.True(t, created, "the stale group doesn't count toward the cap")
	}
	_, err = repo.Record(ctx, group("g-c", "c", now), true, old, 3)
	require.ErrorIs(t, err, crashintake.ErrStackFull)
	created, err = repo.Record(ctx, group("g-again", "a", now), true, old, 3)
	require.NoError(t, err)
	assert.False(t, created, "a repeat still counts on a full stack")
	_, err = repo.Record(ctx, group("g-d", "d", now), false, cutoff, 3)
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "with new groups closed an unknown fingerprint is refused")
	assert.Equal(t, 3, rows())

	n, err := store.EventRetention.DeleteErrorGroupsBefore(ctx, cutoff, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	_, err = repo.Group(ctx, "g-old")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Equal(t, 2, rows())
}
