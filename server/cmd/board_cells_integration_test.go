package main

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// brokenRules is every listed invariant this database breaks now, by name.
func brokenRules(t *testing.T, f permFixture) map[string][]string {
	t.Helper()
	got, err := storage.CheckInvariants(t.Context(), f.db, true)
	require.NoError(t, err)
	out := map[string][]string{}
	for _, v := range got {
		out[v.Name] = v.Keys
	}
	return out
}

// cardsIn is the titles of a project's tickets in one lane, in the order the board shows them; an empty lane is the uncategorized one.
func cardsIn(t *testing.T, f permFixture, projectID, laneID string) []string {
	t.Helper()
	ts, err := f.svc.ticketsSvc.ListByProject(as(uOwner), projectID)
	require.NoError(t, err)
	slices.SortFunc(ts, func(a, b *tickets.Ticket) int { return a.Position - b.Position })
	var out []string
	for _, tk := range ts {
		if tk.CategoryID == laneID {
			out = append(out, tk.Title)
		}
	}
	return out
}

// The slot an un-merged card left may be another card's by then: it takes the slot back and pushes that card down.
func TestUnmerge_IntoASlotTakenSince_KeepsOneCardPerSlot(t *testing.T) {
	parallel(t)
	f, _ := subFixture(t)
	shop, err := f.svc.workspaceSvc.Create(as(uOwner), wsDefault, "Shop", "SHOP", "")
	require.NoError(t, err)
	keep, dup := newTicket(t, f, shop.ID, "Login times out"), newTicket(t, f, shop.ID, "Login timeout")
	_, err = f.svc.ticketsSvc.Merge(signedIn(uOwner), dup.ID, keep.ID)
	require.NoError(t, err)
	newTicket(t, f, shop.ID, "Filed while merged")

	device, ok := identity.OwnDeviceFrom(signedIn(uOwner))
	require.True(t, ok)
	require.NoError(t, f.svc.ticketsSvc.Unmerge(device, dup.ID))
	assert.Equal(t, []string{"Login times out", "Login timeout", "Filed while merged"}, cardsIn(t, f, shop.ID, ""))
	assert.Empty(t, brokenRules(t, f))
}

// A deleted lane's cards go below the uncategorized ones, in the order they had.
func TestDeleteCategory_ItsCards_KeepOneCardPerSlot(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	shop, err := f.svc.workspaceSvc.Create(as(uOwner), wsDefault, "Shop", "SHOP", "")
	require.NoError(t, err)
	lane, err := f.svc.workspaceSvc.CreateCategory(as(uOwner), shop.ID, "Sprint 1", "", nil)
	require.NoError(t, err)
	for _, title := range []string{"lane one", "lane two"} {
		newTicket(t, f, shop.ID, title, tickets.CreateOptions{CategoryID: lane.ID})
	}
	newTicket(t, f, shop.ID, "loose one")
	newTicket(t, f, shop.ID, "loose two")

	require.NoError(t, f.svc.workspaceSvc.DeleteCategory(as(uOwner), lane.ID))
	assert.Equal(t, []string{"loose one", "loose two", "lane one", "lane two"}, cardsIn(t, f, shop.ID, ""))
	assert.Empty(t, brokenRules(t, f))
}

// columnsThen runs once after the project's columns were read, before the ticket is written.
type columnsThen struct {
	tickets.StatusStore
	run func()
}

func (c columnsThen) Columns(ctx context.Context, projectID string) ([]tickets.Column, error) {
	cols, err := c.StatusStore.Columns(ctx, projectID)
	c.run()
	return cols, err
}

// A card moved into a column someone deletes at that moment is refused and stays where it was.
func TestUpdateStatus_IntoAColumnBeingDeleted_IsRefused(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	col, err := f.svc.workspaceSvc.CreateStatus(as(uOwner), pGeneral, "Blocked", "progress", "")
	require.NoError(t, err)
	svc := tickets.NewService(f.store.Tickets, columnsThen{f.store.Statuses, func() {
		require.NoError(t, f.svc.workspaceSvc.DeleteStatus(as(uOwner), col.ID))
	}}, nil)
	svc.SetGate(f.svc.accessSvc)

	_, err = svc.UpdateStatus(as(uOwner), f.ticket.ID, tickets.Status(col.ID))
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	got, err := f.svc.ticketsSvc.Get(as(uOwner), f.ticket.ID)
	require.NoError(t, err)
	assert.Equal(t, f.ticket.Status, got.Status)
	assert.Empty(t, brokenRules(t, f))
}

// A project always has a backlog column, where new tickets land: its last one is neither deleted nor given another stage,
// and either is fine once there is another.
func TestStatus_TheLastBacklogColumn_Stays(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	w, ctx := f.svc.workspaceSvc, as(uOwner)
	shop, err := w.Create(ctx, wsDefault, "Shop", "SHOP", "")
	require.NoError(t, err)
	cols, err := w.ListStatusesByProject(ctx, shop.ID)
	require.NoError(t, err)
	backlog := cols[0]
	require.Equal(t, workspace.StatusKindBacklog, backlog.Kind)

	_, err = w.RenameStatus(ctx, backlog.ID, "Done already", workspace.StatusKindDone, "")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, "add another one first")
	require.ErrorIs(t, w.DeleteStatus(ctx, backlog.ID), apperrs.ErrConflict)
	_, err = w.RenameStatus(ctx, backlog.ID, "Ideas", workspace.StatusKindBacklog, "")
	require.NoError(t, err, "a rename within the stage")
	for _, c := range cols[1:] {
		require.NoError(t, w.DeleteStatus(ctx, c.ID), "columns of the other stages all go")
	}
	assert.Equal(t, backlog.ID, string(newTicket(t, f, shop.ID, "Lands in the backlog").Status))

	second, err := w.CreateStatus(ctx, shop.ID, "Inbox", workspace.StatusKindBacklog, "")
	require.NoError(t, err)
	_, err = w.RenameStatus(ctx, backlog.ID, "Doing", workspace.StatusKindProgress, "")
	require.NoError(t, err)
	require.ErrorIs(t, w.DeleteStatus(ctx, second.ID), apperrs.ErrConflict)
}

// Every way a ticket gets a lane or a type refuses another project's, and hands out nothing written in that project.
func TestTicket_LaneOrTypeOfAnotherProject_IsRefused(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	lane, err := f.svc.workspaceSvc.CreateCategory(as(uOwner), vault, "Vault lane", "", nil)
	require.NoError(t, err)
	kind, err := f.svc.workspaceSvc.CreateTicketType(as(uOwner), vault, "Vault type", "")
	require.NoError(t, err)
	_, err = f.svc.workspaceSvc.SetTicketTypeTemplate(as(uOwner), kind.ID, "vault template text")
	require.NoError(t, err)
	create := func(opt tickets.CreateOptions) func() error {
		return func() error {
			tk, err := f.svc.ticketsSvc.Create(as(uWriter), pGeneral, "Login", "", "", "", opt)
			assert.Nil(t, tk)
			return err
		}
	}
	for name, write := range map[string]func() error{
		"create in the lane":   create(tickets.CreateOptions{CategoryID: lane.ID}),
		"create with the type": create(tickets.CreateOptions{TypeID: kind.ID, ViaMCP: true}),
		"change to the type":   func() error { _, err := f.svc.ticketsSvc.SetType(as(uWriter), f.ticket.ID, kind.ID); return err },
		"move into the lane":   func() error { return f.svc.workspaceSvc.MoveTicketToCategory(as(uWriter), f.ticket.ID, lane.ID) },
		"a type that is gone":  func() error { _, err := f.svc.ticketsSvc.SetType(as(uWriter), f.ticket.ID, "tt-gone"); return err },
		"create, type gone":    create(tickets.CreateOptions{TypeID: "tt-gone"}),
		"create, lane gone":    create(tickets.CreateOptions{CategoryID: "c-gone"}),
	} {
		t.Run(name, func(t *testing.T) { //nolint:paralleltest // shares the fixture
			err := write()
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.NotContains(t, err.Error(), "Vault", "the refusal names nothing of the other project")
		})
	}
	assert.Empty(t, brokenRules(t, f))
}
