package main

import (
	"cmp"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mcp/composite"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestIntegration_TicketPriority_SetRefusesWhatItMustAndRecordsTheChange: an unknown priority and a reader are refused
// and change nothing; a set priority is in the history, and clearing it takes the ticket back to none.
func TestIntegration_TicketPriority_SetRefusesWhatItMustAndRecordsTheChange(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	tk, err := s.Create(as(uOwner), pGeneral, "Checkout fails", "", "", "", tickets.CreateOptions{Priority: "High "})
	require.NoError(t, err)
	assert.Equal(t, tickets.PriorityHigh, tk.Priority, "create takes a priority, in any case")

	_, err = s.SetPriority(as(uOwner), tk.ID, "critical")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.SetPriority(as(uReader), tk.ID, "urgent")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "priority is a tickets:write change")
	_, err = s.Create(as(uOwner), pGeneral, "Bad", "", "", "", tickets.CreateOptions{Priority: "p0"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	_, err = s.SetPriority(as(uWriter), tk.ID, "urgent")
	require.NoError(t, err)
	hist, err := s.History(as(uOwner), tk.ID)
	require.NoError(t, err)
	require.NotEmpty(t, hist.Changes)
	assert.Equal(t, [3]string{tickets.FieldPriority, "high", "urgent"}, [3]string{hist.Changes[0].Field, hist.Changes[0].From, hist.Changes[0].To})

	cleared, err := s.SetPriority(as(uWriter), tk.ID, "")
	require.NoError(t, err)
	got, err := s.Get(as(uOwner), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.PriorityNone, cleared.Priority)
	assert.Equal(t, tickets.PriorityNone, got.Priority)
}

// TestIntegration_TicketPriority_ListShowsEachViewerWhatTheRowByRowCheckShowed: ticket_list's priority filter, run in
// SQL, keeps for every viewer what reading each ticket they may see keeps, highest priority first, then oldest.
func TestIntegration_TicketPriority_ListShowsEachViewerWhatTheRowByRowCheckShowed(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	all, err := f.svc.ticketsSvc.List(as(uOwner))
	require.NoError(t, err)
	require.Greater(t, len(all), 2, "the fixture holds tickets in more than one project")
	levels := []string{"high", "urgent", "", "low"}
	urgentOrHigh := map[string]bool{}
	for i, tk := range all {
		_, err := f.svc.ticketsSvc.SetPriority(as(uOwner), tk.ID, levels[i%len(levels)])
		require.NoError(t, err)
		// Due dates and next moves in creation order, which priority order reverses for the first two.
		_, err = f.svc.ticketsSvc.SetDueOn(as(uOwner), tk.ID, fmt.Sprintf("2026-10-%02d", i+1))
		require.NoError(t, err)
		_, err = f.svc.ticketsSvc.SetPerson(as(uOwner), tk.ID, tickets.RoleDeveloper, uOwner)
		require.NoError(t, err)
		urgentOrHigh[tk.ID] = i%len(levels) < 2
	}
	list := tool(t, composite.TicketTools(f.svc.ticketsSvc, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_list")
	// A priority filter beside next_move or a due range narrows their list and keeps its order.
	for _, other := range []string{`"next_move":"me",`, `"due_from":"2026-10-01","due_to":"2026-10-31",`} {
		want := slices.DeleteFunc(pageThrough(t, f.svc.accessSvc, list, uOwner, other), func(id string) bool { return !urgentOrHigh[id] })
		require.Len(t, want, 2, other)
		assert.Equal(t, want, pageThrough(t, f.svc.accessSvc, list, uOwner, other+`"priority":["urgent","high"],`), other)
	}

	sawAny := false
	for _, user := range []string{uOwner, uReader, uWriter, uPlain, uOverwrite, uOutsider, uClient, uUnlisted, uNoRole} {
		t.Run(user, func(t *testing.T) {
			readable, err := f.svc.ticketsSvc.List(as(user))
			require.NoError(t, err)
			want := slices.DeleteFunc(readable, func(tk *tickets.Ticket) bool {
				return tk.Priority != tickets.PriorityUrgent && tk.Priority != tickets.PriorityHigh
			})
			slices.SortFunc(want, func(a, b *tickets.Ticket) int {
				return cmp.Or(b.Priority.Rank()-a.Priority.Rank(), a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
			})
			got := pageThrough(t, f.svc.accessSvc, list, user, `"priority":["urgent","high"],`)
			assert.Equal(t, ticketIDs(want), got)
			sawAny = sawAny || len(got) > 0
		})
	}
	assert.True(t, sawAny, "some viewer saw a ticket, or the check proves nothing")
}
