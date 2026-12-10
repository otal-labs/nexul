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
