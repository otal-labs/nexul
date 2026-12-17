package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// devStatusCost asks for the PR counts of n cards the reader may read and n in a project hidden from them, and returns
// the statements that runs for the reader and the cards it counts.
func devStatusCost(t *testing.T, n int) (statements int64, counted int) {
	t.Helper()
	f, st := newCountedFixture(t)
	ctx := as(uOwner)
	hidden, err := f.svc.workspaceSvc.Create(ctx, wsDefault, "Hidden", fmt.Sprintf("HID%d", n), "")
	require.NoError(t, err)
	ids := make([]string, 0, 2*n)
	for i := range n {
		for _, projectID := range []string{pGeneral, hidden.ID} {
			card, err := f.svc.ticketsSvc.Create(ctx, projectID, fmt.Sprintf("Card %d", i), "", "", "")
			require.NoError(t, err)
			ids = append(ids, card.ID)
		}
	}
	reader := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uReader}), f.svc.accessSvc.NewMemo())
	st.Reset()
	counts, err := f.svc.ticketsSvc.DevStatus(reader, ids)
	require.NoError(t, err)
	return st.Count(), len(counts)
}

// TestStatements_BoardDevStatusCostsTheSameForAnyNumberOfCards: the board's PR counts read every card's ticket in one
// statement, never one per card.
func TestStatements_BoardDevStatusCostsTheSameForAnyNumberOfCards(t *testing.T) {
	t.Parallel()
	few, fewCounted := devStatusCost(t, 2)
	many, manyCounted := devStatusCost(t, 12)
	assert.Equal(t, 2, fewCounted, "the hidden project's cards are left out")
	assert.Equal(t, 12, manyCounted)
	assert.Equal(t, few, many)
}
