package storage

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestTicketsRepo_LapseClaims_ReadsTheSameAtAnyCount: a lapse pass costs a fixed set of statements plus the one outbox
// row each lapsed claim publishes, so the loop runs no read per ticket however many claims fall due together.
func TestTicketsRepo_LapseClaims_ReadsTheSameAtAnyCount(t *testing.T) {
	now := time.Now()
	pass := func(n int) (int64, int) {
		s, st := newCountedStore(t)
		for i := range n {
			_, err := s.db.Exec(`INSERT INTO tickets (id, title, body, status, created_at, updated_at, claim_id, claimed_by, claimed_until)
				VALUES (?, 'Lapsing', '', 'open', 1, 1, ?, 'alice', ?)`, fmt.Sprintf("t-%d", i), fmt.Sprintf("c-%d", i), now.Add(-time.Minute).Unix())
			require.NoError(t, err)
		}
		st.Reset()
		lapsed, err := s.Tickets.LapseClaims(t.Context(), now, func(ts []*tickets.Ticket) []eventbus.OutboxEvent {
			out := make([]eventbus.OutboxEvent, 0, len(ts))
			for _, tk := range ts {
				out = append(out, eventbus.OutboxEvent{ID: "e-" + tk.ID, Topic: tickets.TopicClaimExpired, Payload: tk.Claim})
			}
			return out
		})
		require.NoError(t, err)
		return st.Count(), lapsed
	}
	one, oneLapsed := pass(1)
	many, manyLapsed := pass(20)
	assert.Equal(t, 1, oneLapsed)
	assert.Equal(t, 20, manyLapsed)
	assert.Equal(t, one+19, many, "only the outbox row per lapsed claim grows with the count")
}

// TestTicketsRepo_ClaimWrites_TakeOnlyAFreeTicketAndRenewOnlyTheirOwnClaim: the conditional statements that keep two
// workers off one ticket refuse a live claim, take over a lapsed one, and renew only the stored id for its holder.
func TestTicketsRepo_ClaimWrites_TakeOnlyAFreeTicketAndRenewOnlyTheirOwnClaim(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now()
	_, err := s.db.Exec(`INSERT INTO tickets (id, title, body, status, created_at, updated_at) VALUES ('t-1', 'Claimed', '', 'open', 1, 1)`)
	require.NoError(t, err)
	until := now.Add(time.Hour)
	claim := tickets.Claim{By: "alice", Until: &until}

	released, err := s.Tickets.ReleaseClaim(ctx, "t-1")
	require.NoError(t, err)
	assert.False(t, released, "a free ticket has no claim to release")
	require.NoError(t, s.Tickets.TakeClaim(ctx, "t-1", "c-alice", claim, now))
	require.ErrorIs(t, s.Tickets.TakeClaim(ctx, "t-1", "c-bob", tickets.Claim{By: "bob", Until: &until}, now), apperrs.ErrConflict)
	require.ErrorIs(t, s.Tickets.RenewClaim(ctx, "t-1", "c-bob", "alice", until), apperrs.ErrConflict, "an id the claim does not hold")
	require.ErrorIs(t, s.Tickets.RenewClaim(ctx, "t-1", "c-alice", "bob", until), apperrs.ErrConflict, "the right id from someone else")
	require.NoError(t, s.Tickets.RenewClaim(ctx, "t-1", "c-alice", "alice", until.Add(time.Hour)))

	later := until.Add(2 * time.Hour)
	require.NoError(t, s.Tickets.TakeClaim(ctx, "t-1", "c-bob", tickets.Claim{By: "bob", Until: &later}, until.Add(time.Hour+time.Second)), "a lapsed claim is taken over")
	got, err := s.Tickets.GetByID(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, "bob", got.Claim.By)
	require.ErrorIs(t, s.Tickets.RenewClaim(ctx, "t-1", "c-alice", "alice", later), apperrs.ErrConflict, "a claim retaken under another id")
	released, err = s.Tickets.ReleaseClaim(ctx, "t-1")
	require.NoError(t, err)
	assert.True(t, released)
}
