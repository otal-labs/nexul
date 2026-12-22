package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// subFixture is the permission fixture plus a second project the reader and writer cannot open, and board columns.
func subFixture(t *testing.T) (permFixture, string) {
	t.Helper()
	f := newPermFixture(t)
	now := time.Now()
	require.NoError(t, f.store.Projects.Create(context.Background(), &workspace.Project{ID: "project-vault", Name: "Vault", Prefix: "VLT", WorkspaceID: wsDefault, CreatedAt: now, UpdatedAt: now}))
	_, err := f.db.Exec(`INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES
		('s-todo', 'project-general', 'Todo', 10, 'backlog', '', 1, 1),
		('s-doing', 'project-general', 'In progress', 11, 'progress', '', 1, 1),
		('s-done', 'project-general', 'Done', 12, 'done', '', 1, 1)`)
	require.NoError(t, err)
	return f, "project-vault"
}

func newTicket(t *testing.T, f permFixture, projectID, title string, opts ...tickets.CreateOptions) *tickets.Ticket {
	t.Helper()
	tk, err := f.svc.ticketsSvc.Create(as(uOwner), projectID, title, "", "", "", opts...)
	require.NoError(t, err)
	return tk
}

// TestSubTickets_RefusesWhatWouldBreakTheOneLevelTree: each refusal says why, and none writes a link.
func TestSubTickets_RefusesWhatWouldBreakTheOneLevelTree(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	epic := newTicket(t, f, pGeneral, "Checkout epic")
	child := newTicket(t, f, pGeneral, "Card form", tickets.CreateOptions{ParentID: epic.ID})
	loose := newTicket(t, f, pGeneral, "Receipts")
	elsewhere := newTicket(t, f, vault, "Vault ticket")
	svc := f.svc.ticketsSvc

	cases := []struct {
		name, as, id, parent, want, says string
	}{
		{"its own parent", uWriter, loose.ID, loose.ID, invalid, "own parent"},
		{"a parent in another project", uOwner, loose.ID, elsewhere.ID, invalid, "another project"},
		{"a parent that is a sub-ticket", uWriter, loose.ID, child.ID, conflict, "itself a sub-ticket"},
		{"a ticket with sub-tickets of its own", uWriter, epic.ID, loose.ID, conflict, "sub-tickets of its own"},
		{"a reader, who cannot write", uReader, loose.ID, epic.ID, forbidden, ""},
	}
	for _, c := range cases {
		_, err := svc.SetParent(as(c.as), c.id, c.parent)
		require.Equal(t, c.want, outcome(err), c.name)
		if c.says != "" {
			assert.ErrorContains(t, err, c.says, c.name)
		}
	}
	_, err := svc.Create(as(uOwner), vault, "Filed under another project", "", "", "", tickets.CreateOptions{ParentID: epic.ID})
	assert.Equal(t, invalid, outcome(err), "create checks the same rules")

	set, err := svc.Links(as(uWriter), epic.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{child.ID}, linkedIDs(set.Children), "no refused call wrote a link")

	set, err = svc.SetParent(as(uWriter), loose.ID, epic.ID)
	require.NoError(t, err)
	assert.Equal(t, epic.ID, set.Parent.ID)
	other := newTicket(t, f, pGeneral, "Shipping epic")
	set, err = svc.SetParent(as(uWriter), loose.ID, other.ID)
	require.NoError(t, err)
	assert.Equal(t, other.ID, set.Parent.ID, "a new parent replaces the old one")
	set, err = svc.RemoveParent(as(uWriter), loose.ID)
	require.NoError(t, err)
	assert.Nil(t, set.Parent)
	listed, total, err := svc.PageTickets(as(uReader), tickets.TicketFilter{ParentID: epic.ID}, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, child.ID, listed[0].ID, "the parent filter keeps its sub-tickets only")
}

// TestSubTickets_DeletingOrMovingAParentLeavesItsChildrenAsTheyWere: the children become top-level tickets in their
// own columns; nothing moves a child, so none ever lands in a column that starts a run.
func TestSubTickets_DeletingOrMovingAParentLeavesItsChildrenAsTheyWere(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	svc := f.svc.ticketsSvc
	epic := newTicket(t, f, pGeneral, "Checkout epic", tickets.CreateOptions{Status: "s-todo"})
	child := newTicket(t, f, pGeneral, "Card form", tickets.CreateOptions{ParentID: epic.ID, Status: "s-todo"})
	_, err := svc.UpdateStatus(as(uWriter), epic.ID, "s-doing")
	require.NoError(t, err)

	moved := newTicket(t, f, pGeneral, "Shipping epic")
	stays := newTicket(t, f, pGeneral, "Rates", tickets.CreateOptions{ParentID: moved.ID})
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(as(uOwner), moved.ID, vault))
	payload, err := json.Marshal(workspace.TicketProjectChangedEvent{TicketID: moved.ID, ProjectID: vault, PreviousProjectID: pGeneral})
	require.NoError(t, err)
	require.NoError(t, svc.HandleProjectChanged(context.Background(), eventbus.Event{Payload: payload}))
	set, err := svc.Links(as(uOwner), stays.ID)
	require.NoError(t, err)
	assert.Nil(t, set.Parent, "a parent moved to another project leaves its sub-tickets behind")

	require.NoError(t, svc.Delete(as(uOwner), epic.ID))
	got, err := svc.Get(as(uOwner), child.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.Status("s-todo"), got.Status, "the child keeps its column through its parent's move and delete")
	set, err = svc.Links(as(uOwner), child.ID)
	require.NoError(t, err)
	assert.Nil(t, set.Parent, "a deleted parent's sub-tickets stay, top-level")
}

// TestSubTickets_NeitherEndRevealsATicketTheReaderCannotOpen: a link that crosses projects, as one does between a move
// and its detach, shows neither end to a reader of only one side, and counts for nobody.
func TestSubTickets_NeitherEndRevealsATicketTheReaderCannotOpen(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	migrated.PlantsBrokenRows(t)
	svc := f.svc.ticketsSvc
	epic := newTicket(t, f, pGeneral, "Checkout epic")
	done := newTicket(t, f, pGeneral, "Card form", tickets.CreateOptions{ParentID: epic.ID, Status: "s-done"})
	newTicket(t, f, pGeneral, "Receipts", tickets.CreateOptions{ParentID: epic.ID, Status: "s-todo"})
	hidden := newTicket(t, f, vault, "Vault child")
	vaultEpic := newTicket(t, f, vault, "Vault epic")
	ctx := context.Background()
	// Written directly, since the store refuses a parent in another project.
	for child, parent := range map[string]string{hidden.ID: epic.ID, done.ID: vaultEpic.ID} {
		_, err := f.db.ExecContext(ctx, `DELETE FROM ticket_links WHERE ticket_id = ? AND kind = 'parent'`, child)
		require.NoError(t, err)
		_, err = f.db.ExecContext(ctx, `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, 'parent', ?, 1)`, child, parent)
		require.NoError(t, err)
	}

	set, err := svc.Links(as(uReader), epic.ID)
	require.NoError(t, err)
	assert.Len(t, set.Children, 1, "the vault child stays hidden from a reader of the parent")
	set, err = svc.Links(as(uReader), done.ID)
	require.NoError(t, err)
	assert.Nil(t, set.Parent, "the vault parent stays hidden from a reader of the child")

	progress, err := svc.SubProgress(as(uReader))
	require.NoError(t, err)
	assert.Equal(t, map[string]tickets.SubProgress{epic.ID: {Done: 0, Total: 1}}, progress)
	progress, err = svc.SubProgress(as(uOwner))
	require.NoError(t, err)
	assert.Equal(t, map[string]tickets.SubProgress{epic.ID: {Done: 0, Total: 1}}, progress, "a cross-project link counts even for the owner never")
}

// TestStatements_SubTicketCountsCostTheSameAtAnyLength: the board's counts are one read for every parent it shows.
func TestStatements_SubTicketCountsCostTheSameAtAnyLength(t *testing.T) {
	parallel(t)
	cost := func(n int) int64 {
		f, st := newCountedFixture(t)
		ids := grow(t, f, n)
		for i := 1; i+1 < len(ids); i += 2 {
			_, err := f.svc.ticketsSvc.SetParent(as(uOwner), ids[i+1], ids[i])
			require.NoError(t, err)
		}
		ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uReader}), f.svc.accessSvc.NewMemo())
		st.Reset()
		progress, err := f.svc.ticketsSvc.SubProgress(ctx)
		require.NoError(t, err)
		require.Len(t, progress, n/2)
		return st.Count()
	}
	assert.Equal(t, cost(2), cost(12))
}

func linkedIDs(ts []tickets.LinkedTicket) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
