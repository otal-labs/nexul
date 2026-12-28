package tickets

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// client-core/ticketOrder.test.ts holds the same number: the two must agree, or every move is read again.
func TestCheckOrder_AgreesWithTheClients(t *testing.T) {
	assert.Equal(t, uint32(2166136261), CheckOrder(nil))
	assert.Equal(t, uint32(1782331118), CheckOrder(map[string]int{"01a2bb38-ef80-7b99-bc09-6cd6a8ce701e": 0, "t-2": 17, "t-3": 1204}))
}

func TestPlacedTicket_IsTheTicketWithTheOrderBesideIt(t *testing.T) {
	ticket := Ticket{ID: "t-1", Title: "Export hangs", Position: 3, Developer: "alice", UpdatedAt: time.Unix(5, 9)}
	asIs, err := json.Marshal(ticket)
	require.NoError(t, err)
	placed, err := json.Marshal(PlacedTicket{Ticket: &ticket, Order: OrderChange{From: 3, To: 4, By: 1, Check: 7}})
	require.NoError(t, err)
	var want, got map[string]any
	require.NoError(t, json.Unmarshal(asIs, &want))
	require.NoError(t, json.Unmarshal(placed, &got))

	want["order"] = map[string]any{"from": 3.0, "to": 4.0, "by": 1.0, "check": 7.0}
	assert.Equal(t, want, got)
}
