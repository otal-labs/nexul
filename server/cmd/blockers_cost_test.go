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

// blockersCost blocks n more tickets the reader may read and n in a project hidden from them, then returns the
// statements the board's blockers read runs for the reader and the blocked tickets it shows.
func blockersCost(t *testing.T, n int) (statements int64, shown int) {
	t.Helper()
	f, st := newCountedFixture(t)
	ctx := as(uOwner)
	hidden, err := f.svc.workspaceSvc.Create(ctx, wsDefault, "Hidden", fmt.Sprintf("HID%d", n), "")
	require.NoError(t, err)
	for i := range n {
		for _, projectID := range []string{pGeneral, hidden.ID} {
			blocked, err := f.svc.ticketsSvc.Create(ctx, projectID, fmt.Sprintf("Blocked %d", i), "", "", "")
			require.NoError(t, err)
			blocker, err := f.svc.ticketsSvc.Create(ctx, projectID, fmt.Sprintf("Blocker %d", i), "", "", "")
			require.NoError(t, err)
			_, err = f.svc.ticketsSvc.AddBlocker(ctx, blocked.ID, blocker.ID)
			require.NoError(t, err)
		}
	}
	reader := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uReader}), f.svc.accessSvc.NewMemo())
	st.Reset()
	out, err := f.svc.ticketsSvc.UnclearedBlockers(reader)
	require.NoError(t, err)
	return st.Count(), len(out)
}

// TestStatements_BoardBlockersCostTheSameForAnyNumberOfBlockedTickets: the board reads every blocked ticket it may
// show and its blockers in one statement, filtered by the reader's projects in SQL, never loading a ticket per row.
func TestStatements_BoardBlockersCostTheSameForAnyNumberOfBlockedTickets(t *testing.T) {
	t.Parallel()
	few, fewShown := blockersCost(t, 2)
	many, manyShown := blockersCost(t, 12)
	assert.Equal(t, 2, fewShown, "the hidden project's blocked tickets are left out")
	assert.Equal(t, 12, manyShown)
	assert.Equal(t, few, many)
}
