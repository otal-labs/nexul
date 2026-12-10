package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0228_ExistingTicketsAreUnclaimedAndTheDeadlineReadsItsIndex upgrades a database with a ticket on it: the
// ticket holds no claim, and the expiry loop's next-deadline read, made on every ticket commit, walks the claim index
// rather than every ticket.
func TestMigration0228_ExistingTicketsAreUnclaimedAndTheDeadlineReadsItsIndex(t *testing.T) {
	db := migrateBefore(t, "0228")
	_, err := db.Exec(`INSERT INTO tickets (id, title, body, status, created_at, updated_at) VALUES ('t-old', 'Old', '', 'open', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "0228 and every later migration apply on top, as an upgrade would")

	repo := &TicketsRepo{db: db, q: sqlcgen.New(db)}
	got, err := repo.GetByID(t.Context(), "t-old")
	require.NoError(t, err)
	assert.Nil(t, got.Claim)
	_, ok, err := repo.NextClaimDeadline(t.Context())
	require.NoError(t, err)
	assert.False(t, ok, "no claim is live after the upgrade")

	plan := queryPlan(t, db, `SELECT MIN(claimed_until) FROM tickets WHERE claimed_until IS NOT NULL`)
	assert.Contains(t, plan, "idx_tickets_claimed_until", plan)
}
