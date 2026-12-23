package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTicketsRepo_Ready_StrangerTestReadsTheMessageIndex: ready's stranger test looks a ticket's source message up by
// index, so leaving bot posts out costs no scan of every message.
func TestTicketsRepo_Ready_StrangerTestReadsTheMessageIndex(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	rows, err := s.db.QueryContext(t.Context(), `EXPLAIN QUERY PLAN SELECT t.id FROM tickets t WHERE `+outsideInput)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var plan string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
		plan += detail + "\n"
	}
	require.NoError(t, rows.Err())
	assert.Contains(t, plan, "idx_messages_ticket", plan)
}

// TestTicketsRepo_ListByKey_StartsFromTheProjects: a key such as REF-102 is looked up on nearly every call an agent
// makes about a ticket, and read every ticket of the instance.
func TestTicketsRepo_ListByKey_StartsFromTheProjects(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	_, err := s.Tickets.ListByKey(t.Context(), "REF", 102)
	require.NoError(t, err)
	query, args := st.Last()
	plan := queryPlan(t, s.db, query, args...)
	assert.Contains(t, plan, "SEARCH tickets USING INDEX idx_tickets_project_number (project_id=? AND number=?)", plan)
}
