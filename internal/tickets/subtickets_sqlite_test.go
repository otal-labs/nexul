package tickets_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/tickets"
)

// narrowedRun is alice's play run on its own token held to Tickets and docs, as a Split with AI run reaches the service.
func narrowedRun() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "alice", Toolset: string(mcptool.ToolsetTicketsDocs)})
}

// TestSubTickets_NarrowedRun_StopsAtTheCapAndAPersonDoesNot holds one planning run to a bounded split: past the cap a
// narrowed run can neither file nor attach another sub-ticket under the goal, while a person still can.
func TestSubTickets_NarrowedRun_StopsAtTheCapAndAPersonDoesNot(t *testing.T) {
	m := newMerges(t)
	goal := m.keep
	for i := range tickets.MaxRunChildren {
		_, err := m.svc.Create(narrowedRun(), "project-general", fmt.Sprintf("Piece %d", i+1), "", "", "",
			tickets.CreateOptions{ParentID: goal.ID, ViaMCP: true})
		require.NoError(t, err)
	}

	_, err := m.svc.Create(narrowedRun(), "project-general", "One too many", "", "", "", tickets.CreateOptions{ParentID: goal.ID, ViaMCP: true})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = m.svc.SetParent(narrowedRun(), m.dup.ID, goal.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "attaching an existing ticket counts too")
	links, err := m.svc.Links(person(), goal.ID)
	require.NoError(t, err)
	assert.Len(t, links.Children, tickets.MaxRunChildren, "a refused one leaves nothing behind")

	_, err = m.svc.SetParent(person(), m.dup.ID, goal.ID)
	require.NoError(t, err, "a person is not capped")
}

// TestSubTickets_NarrowedRun_ParallelCallsAtTheCapLandOnlyOne holds the cap inside the write: an agent sending parallel
// creates and attaches at one below the cap gets exactly one sub-ticket in.
func TestSubTickets_NarrowedRun_ParallelCallsAtTheCapLandOnlyOne(t *testing.T) {
	m := newMerges(t)
	goal := m.keep
	for i := range tickets.MaxRunChildren - 1 {
		_, err := m.svc.Create(narrowedRun(), "project-general", fmt.Sprintf("Piece %d", i+1), "", "", "",
			tickets.CreateOptions{ParentID: goal.ID, ViaMCP: true})
		require.NoError(t, err)
	}
	loose := make([]string, 8)
	for i := range loose {
		loose[i] = m.ticket(t, fmt.Sprintf("Loose %d", i+1)).ID
	}

	var landed atomic.Int32
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			var err error
			if i%2 == 0 {
				_, err = m.svc.SetParent(narrowedRun(), loose[i/2], goal.ID)
			}
			if i%2 == 1 {
				_, err = m.svc.Create(narrowedRun(), "project-general", fmt.Sprintf("Racer %d", i), "", "", "",
					tickets.CreateOptions{ParentID: goal.ID, ViaMCP: true})
			}
			if err == nil {
				landed.Add(1)
				return
			}
			assert.ErrorIs(t, err, apperrs.ErrConflict)
		})
	}
	wg.Wait()

	assert.Equal(t, int32(1), landed.Load())
	links, err := m.svc.Links(person(), goal.ID)
	require.NoError(t, err)
	assert.Len(t, links.Children, tickets.MaxRunChildren)
}
