package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/plays"
)

// TestPlaysFacts_NameWhoHoldsALiveClaim: a stage move and a dry run read the same holder, and neither a lapsed nor a
// released claim names one.
func TestPlaysFacts_NameWhoHoldsALiveClaim(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	s := f.svc.ticketsSvc
	tk, err := s.Create(as(uOwner), "project-general", "Login fails", "", "", "")
	require.NoError(t, err)
	facts := playsFacts{store: f.store}
	holders := func() []string {
		one, err := facts.Facts(ctx, plays.TargetTicket, tk.ID)
		require.NoError(t, err)
		all, err := facts.WorkspaceTickets(ctx, "workspace-default")
		require.NoError(t, err)
		for _, tf := range all {
			if tf.ID == tk.ID {
				return []string{one.ClaimedBy, tf.ClaimedBy}
			}
		}
		t.Fatal("the workspace read left the ticket out")
		return nil
	}

	held, id, err := s.Claim(as(uOwner), tk.ID, 30, "")
	require.NoError(t, err)
	require.NotEmpty(t, held.Claim.By)
	assert.Equal(t, []string{held.Claim.By, held.Claim.By}, holders())

	_, err = f.db.Exec(`UPDATE tickets SET claimed_until = 1000 WHERE id = ?`, tk.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"", ""}, holders(), "past its end, before the lapse is recorded")

	_, _, err = s.Claim(as(uOwner), tk.ID, 30, id)
	require.NoError(t, err)
	_, err = s.ReleaseClaim(as(uOwner), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"", ""}, holders(), "released")
}
