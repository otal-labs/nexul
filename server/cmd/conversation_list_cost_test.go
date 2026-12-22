package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
)

// The phone lists every thread a person is in, so each one costs its own row and no second read for its ticket's project.
func TestListConversations_AThreadCostsOneRow(t *testing.T) {
	t.Parallel()
	read := func(threads int) (int, int64, int64) {
		f, st, _ := newCountedFixtureDB(t)
		at := time.Now()
		for i := range threads {
			ticket, err := f.svc.ticketsSvc.Create(as(uOwner), pGeneral, fmt.Sprintf("Login times out %d", i), "", "", "")
			require.NoError(t, err)
			id := fmt.Sprintf("thread-%d", i)
			require.NoError(t, f.store.Chat.CreateConversation(t.Context(), &chat.Conversation{ID: id, WorkspaceID: wsDefault, Kind: chat.KindTicketThread, TicketID: ticket.ID, CreatedBy: uOwner, CreatedAt: at, UpdatedAt: at}, []string{uOwner}))
		}
		st.Reset()
		cs, err := f.svc.chatSvc.ListConversations(as(uOwner), wsDefault, uOwner)
		require.NoError(t, err)
		return len(cs), st.Rows(), st.Count()
	}
	few, fewRows, fewStatements := read(3)
	many, manyRows, manyStatements := read(43)
	require.Equal(t, few+40, many)
	assert.Equal(t, fewRows+40, manyRows, "rows read for 40 more threads")
	assert.Equal(t, fewStatements, manyStatements)
}
