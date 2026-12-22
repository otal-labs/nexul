package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

// Most tickets of an old project are done, and what waits on a person is never one of them: their rows are left unread.
func TestTicketsRepo_WhatWaitsOnAPerson_ReadsNoDoneTicketsRow(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	scope := tickets.TicketScope{ProjectIDs: []string{"project-general"}}
	for name, read := range map[string]func() error{
		"a lane's page": func() error {
			_, _, err := s.Tickets.Page(t.Context(), tickets.TicketFilter{WaitingOn: "alice", Lane: tickets.LaneNeedsYou}, scope, paging.Window{Limit: 10})
			return err
		},
		"the lanes' counts": func() error {
			_, err := s.Tickets.LaneCounts(t.Context(), tickets.TicketFilter{WaitingOn: "alice"}, scope)
			return err
		},
		"the waiting list": func() error {
			_, _, err := s.Tickets.Page(t.Context(), tickets.TicketFilter{WaitingOn: "alice"}, scope, paging.Window{Limit: 10})
			return err
		},
	} {
		st.Reset()
		require.NoError(t, read(), name)
		for _, c := range st.Calls() {
			plan := queryPlan(t, s.db, c.Text, c.Args...)
			assert.Contains(t, plan, "SCAN x USING COVERING INDEX idx_tickets_status_category_position", "%s: the done ones go by the index alone", name)
			assert.Contains(t, plan, "SEARCH t USING INTEGER PRIMARY KEY (rowid=?)", "%s: only what is left is read", name)
		}
	}
}
