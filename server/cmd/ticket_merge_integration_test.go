package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/mcp/composite"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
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

// Un-merge points a duplicate's links back without asking whether they still fit, so while it is merged nothing may
// change what they fit with: no blocker or parent on either side of it, and no other project.
func TestMergedDuplicate_ItsLinksAndProject_DoNotChange(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	s, ctx := f.svc.ticketsSvc, signedIn(uOwner)
	keep, dup := newTicket(t, f, pGeneral, "Login times out"), newTicket(t, f, pGeneral, "Login timeout")
	waits, child, other := newTicket(t, f, pGeneral, "Release 2.1"), newTicket(t, f, pGeneral, "Retry the request"), newTicket(t, f, pGeneral, "Top")
	_, err := s.AddBlocker(ctx, waits.ID, dup.ID)
	require.NoError(t, err)
	_, err = s.SetParent(ctx, child.ID, dup.ID)
	require.NoError(t, err)
	_, err = s.SetFoundIn(ctx, dup.ID, other.ID, false)
	require.NoError(t, err)
	_, err = s.Merge(ctx, dup.ID, keep.ID)
	require.NoError(t, err)

	_, err = f.db.ExecContext(ctx, `UPDATE projects SET prefix = 'GEN' WHERE id = ?`, pGeneral)
	require.NoError(t, err)
	refusal := fmt.Sprintf(`GEN-%d "Login timeout" is already merged into another ticket; a person must un-merge it first`, dup.Number)
	for name, change := range map[string]func() error{
		"a blocker of its own":      func() error { _, err := s.AddBlocker(ctx, dup.ID, waits.ID); return err },
		"another waiting on it":     func() error { _, err := s.AddBlocker(ctx, other.ID, dup.ID); return err },
		"a parent of its own":       func() error { _, err := s.SetParent(ctx, dup.ID, other.ID); return err },
		"another as its sub-ticket": func() error { _, err := s.SetParent(ctx, other.ID, dup.ID); return err },
		"where it was found":        func() error { _, err := s.SetFoundIn(ctx, dup.ID, waits.ID, false); return err },
		"not found anywhere":        func() error { _, err := s.RemoveFoundIn(ctx, dup.ID); return err },
		"another project":           func() error { return f.svc.workspaceSvc.MoveTicket(ctx, dup.ID, vault) },
		"a new sub-ticket under it": func() error {
			_, err := s.Create(ctx, pGeneral, "x", "", "", "", tickets.CreateOptions{ParentID: dup.ID})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { //nolint:paralleltest // shares the fixture
			err := change()
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.ErrorContains(t, err, refusal)
		})
	}
	_, err = s.SetFoundIn(ctx, other.ID, dup.ID, false)
	require.NoError(t, err, "a bug may still be found in it")

	device, ok := identity.OwnDeviceFrom(ctx)
	require.True(t, ok)
	require.NoError(t, s.Unmerge(device, dup.ID))
	assert.Empty(t, brokenRules(t, f))
	_, err = s.AddBlocker(ctx, dup.ID, other.ID)
	require.NoError(t, err, "un-merged, it takes links again")
}

// A sub-ticket leaves a parent that moved to another project on its own, also while it is merged into another ticket.
func TestMergedDuplicate_ItsParentMovesToAnotherProject_ItIsDetached(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	s, ctx := f.svc.ticketsSvc, signedIn(uOwner)
	parent, dup, keep := newTicket(t, f, pGeneral, "Sign-in"), newTicket(t, f, pGeneral, "Login timeout"), newTicket(t, f, pGeneral, "Login times out")
	_, err := s.SetParent(ctx, dup.ID, parent.ID)
	require.NoError(t, err)
	_, err = s.Merge(ctx, dup.ID, keep.ID)
	require.NoError(t, err)
	links, err := s.Links(ctx, parent.ID)
	require.NoError(t, err)
	assert.True(t, links.Children[0].Merged, "the parent's page locks the × beside it")

	require.NoError(t, f.svc.workspaceSvc.MoveTicket(ctx, parent.ID, vault))
	moved, err := json.Marshal(map[string]string{"ticket_id": parent.ID})
	require.NoError(t, err)
	require.NoError(t, s.HandleProjectChanged(t.Context(), eventbus.Event{Payload: moved}))
	assert.Empty(t, brokenRules(t, f))

	device, ok := identity.OwnDeviceFrom(ctx)
	require.True(t, ok)
	require.NoError(t, s.Unmerge(device, dup.ID))
	assert.Empty(t, brokenRules(t, f))
}

// A kept ticket can move on while what was merged into it stays, so the refusal to delete it is read by people who may
// not open what stayed.
func TestDeleteKeptTicket_NamesOnlyTheMergedTicketsItsReaderOpens(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	s, ctx := f.svc.ticketsSvc, signedIn(uOwner)
	keep := newTicket(t, f, vault, "Login times out")
	for _, title := range []string{"Vault breach", "Vault keys leaked"} {
		_, err := s.Merge(ctx, newTicket(t, f, vault, title).ID, keep.ID)
		require.NoError(t, err)
	}
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(ctx, keep.ID, pGeneral))
	_, err := s.Merge(ctx, newTicket(t, f, pGeneral, "Login timeout").ID, keep.ID)
	require.NoError(t, err)

	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "project", []string{pGeneral}, access.Targets{UserIDs: []string{uWriter}}, []permissions.Action{permissions.TicketsDelete}, access.StateAllow))

	err = s.Delete(as(uWriter), keep.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.NotContains(t, err.Error(), "Vault")
	assert.NotContains(t, err.Error(), "VLT")
	assert.Contains(t, err.Error(), `"Login timeout", 2 tickets you can't open were merged into "Login times out"`)
	require.ErrorContains(t, s.Delete(ctx, keep.ID), `"Vault breach"`, "the Owner opens them all")
}
