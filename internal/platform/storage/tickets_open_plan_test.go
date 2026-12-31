package storage

import (
	"database/sql/driver"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"

	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

// Every page load reads what waits on a person, so their tickets are found by index and no done one's row is read.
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
			assert.Contains(t, plan, "SEARCH x USING COVERING INDEX idx_tickets_developer_status (developer=?)", name)
			assert.Contains(t, plan, "SEARCH x USING COVERING INDEX idx_tickets_tester_status (tester=?)", name)
			if name != "the waiting list" {
				assert.Contains(t, plan, "SEARCH x USING COVERING INDEX idx_tickets_claimed_by (claimed_by=?)", name)
			}
			assert.NotRegexp(t, `SCAN [tx]( |;|$)`, plan, "%s: no ticket is found by walking the rows", name)
			assert.Contains(t, plan, "SEARCH t USING INTEGER PRIMARY KEY (rowid=?)", "%s: only what is left is read", name)
		}
	}
}

// stageLookups counts the calls of counted_stage, which only the test below runs.
var stageLookups atomic.Int64

// Registered as the program starts: a name registers once in a process, and never beside an open database.
func init() {
	if err := sqlite.RegisterScalarFunction("counted_stage", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		stageLookups.Add(1)
		return args[0], nil
	}); err != nil {
		panic(err)
	}
}

// Every open tab reads a lane again when any ticket moves, so a ticket the person is not on costs no stage lookup.
func TestTicketsRepo_ALane_LooksUpNoStageOfOtherPeoplesTickets(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	_, err := s.db.Exec(`
INSERT INTO statuses (id, project_id, name, position, kind, created_at, updated_at) VALUES ('s-doing', 'project-general', 'Doing', 90, 'progress', 1, 1);
INSERT INTO tickets (id, title, status, developer, project_id, created_at, updated_at) VALUES ('t-alice', 'Hers', 's-doing', 'alice', 'project-general', 1, 1);`)
	require.NoError(t, err)

	scope := tickets.TicketScope{ProjectIDs: []string{"project-general"}}
	st.Reset()
	_, _, err = s.Tickets.Page(t.Context(), tickets.TicketFilter{WaitingOn: "alice", Lane: tickets.LaneNeedsYou}, scope, paging.Window{Limit: 10})
	require.NoError(t, err)
	_, err = s.Tickets.LaneCounts(t.Context(), tickets.TicketFilter{WaitingOn: "alice"}, scope)
	require.NoError(t, err)
	calls := st.Calls()
	require.Len(t, calls, 2, "the page and the counts")

	read := func() int64 {
		stageLookups.Store(0)
		for _, c := range calls {
			text := strings.ReplaceAll(c.Text, "SELECT st.kind FROM", "SELECT counted_stage(st.kind) FROM")
			require.NotEqual(t, c.Text, text)
			rows, err := s.db.Query(text, c.Args...)
			require.NoError(t, err)
			for rows.Next() {
			}
			require.NoError(t, rows.Err())
			require.NoError(t, rows.Close())
		}
		return stageLookups.Load()
	}
	alone := read()
	require.Positive(t, alone, "her own ticket's stage is looked up")
	_, err = s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 50)
INSERT INTO tickets (id, title, status, developer, tester, project_id, created_at, updated_at)
SELECT 't-bob-' || i, 'His', 's-doing', 'bob', 'bob', 'project-general', 1, 1 FROM n`)
	require.NoError(t, err)
	assert.Equal(t, alone, read(), "fifty tickets of somebody else's")
}
