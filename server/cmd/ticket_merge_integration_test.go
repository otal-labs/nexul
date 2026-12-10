package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mcp/composite"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestTicketMerge_OverMCP_OnlyProposesEvenForAPersonsSession holds the two adapters to ADR 0265: merge_into on
// ticket_update answers "proposed" and moves nothing, even on the context a signed-in person's own device carries,
// a reader cannot propose, and the same person merges through the use-case the HTTP route calls.
func TestTicketMerge_OverMCP_OnlyProposesEvenForAPersonsSession(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	dup, err := s.Create(as(uWriter), pGeneral, "Login times out on 3G", "", "", "")
	require.NoError(t, err)
	keep, err := s.Create(as(uWriter), pGeneral, "Login timeout on slow networks", "", "", "")
	require.NoError(t, err)
	update := tool(t, composite.TicketTools(s, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_update")
	session := withTestMemo(identity.WithActor(context.Background(), identity.Actor{ID: uWriter, Session: true}))
	args := json.RawMessage(`{"id":"` + dup.ID + `","merge_into":"` + keep.ID + `"}`)

	_, err = update.Call(as(uReader), args)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	out, err := update.Call(session, args)
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"merge":"proposed"`)
	still, err := s.Get(as(uWriter), dup.ID)
	require.NoError(t, err)
	assert.Equal(t, dup.Status, still.Status, "a proposal leaves the duplicate where it was")

	got, err := s.Merge(session, dup.ID, keep.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.MergeMerged, got.State)
}
