package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

func ptr[T any](v T) *T { return &v }

// TestReleases_RefusesWhatTheCallerMayNotDoAndWhatCannotJoin: each refusal says why, and none changes the release.
func TestReleases_RefusesWhatTheCallerMayNotDoAndWhatCannotJoin(t *testing.T) {
	parallel(t)
	f, _ := subFixture(t)
	svc := f.svc.ticketsSvc
	rel, err := svc.CreateRelease(as(uWriter), pGeneral, "2.4", "2026-12-31")
	require.NoError(t, err)
	archived, err := svc.CreateRelease(as(uWriter), pGeneral, "2.3", "")
	require.NoError(t, err)
	_, err = svc.UpdateRelease(as(uWriter), archived.ID, tickets.ReleasePatch{Archived: ptr(true)})
	require.NoError(t, err)

	_, err = svc.CreateRelease(as(uReader), pGeneral, "2.5", "")
	assert.Equal(t, forbidden, outcome(err), "a reader cannot add a release")
	_, err = svc.CreateRelease(as(uWriter), pGeneral, " ", "")
	assert.Equal(t, invalid, outcome(err), "a release needs a name")
	_, err = svc.UpdateRelease(as(uWriter), rel.ID, tickets.ReleasePatch{Date: ptr("31/12/2026")})
	assert.ErrorContains(t, err, "YYYY-MM-DD")
	_, err = svc.UpdateRelease(as(uWriter), rel.ID, tickets.ReleasePatch{State: ptr(tickets.ReleaseState("released"))})
	assert.Equal(t, invalid, outcome(err), "only planned or shipped")
	_, err = svc.UpdateRelease(as(uReader), rel.ID, tickets.ReleasePatch{Name: ptr("2.4.1")})
	assert.Equal(t, forbidden, outcome(err), "a reader cannot rename one")
	_, err = svc.SetRelease(as(uReader), f.ticket.ID, rel.ID)
	assert.Equal(t, forbidden, outcome(err), "a reader cannot add a ticket")
	_, err = svc.SetRelease(as(uWriter), f.ticket.ID, archived.ID)
	assert.ErrorContains(t, err, "restore it first")

	got, err := svc.GetRelease(as(uReader), rel.ID)
	require.NoError(t, err)
	assert.Equal(t, "2.4", got.Name)
	assert.Equal(t, "2026-12-31", got.Date, "a refused patch changes nothing")
	in, err := svc.TicketRelease(as(uReader), f.ticket.ID)
	require.NoError(t, err)
	assert.Nil(t, in, "no refused call put the ticket in a release")
}

// draftingMeanwhile runs meanwhile once a release's doc is created, before the doc is linked to the release.
type draftingMeanwhile struct {
	tickets.NotesDocs
	meanwhile func()
}

func (d draftingMeanwhile) CreateNotes(ctx context.Context, projectID, title, markdown string) (string, error) {
	id, err := d.NotesDocs.CreateNotes(ctx, projectID, title, markdown)
	d.meanwhile()
	return id, err
}

// Drafting reads every ticket and writes a doc, so the release may be shipped and renamed before the doc is linked to it.
func TestReleases_ShippedWhileItsNotesAreDrafted_StaysShipped(t *testing.T) {
	parallel(t)
	f, _ := subFixture(t)
	svc := f.svc.ticketsSvc
	rel, err := svc.CreateRelease(as(uOwner), pGeneral, "2.4", "")
	require.NoError(t, err)
	svc.SetReleases(f.store.Tickets, draftingMeanwhile{releaseDocs{docs: f.svc.docsSvc, stored: f.store.Docs, access: f.svc.accessSvc, projects: f.store.Projects, members: workspaceMembersStore{members: f.store.WorkspaceMembers}}, func() {
		_, err := svc.UpdateRelease(as(uOwner), rel.ID, tickets.ReleasePatch{State: ptr(tickets.ReleaseShipped), Name: ptr("2.4.0")})
		require.NoError(t, err)
	}})

	draft, err := svc.DraftNotes(as(uOwner), rel.ID)
	require.NoError(t, err)
	got, err := svc.GetRelease(as(uOwner), rel.ID)
	require.NoError(t, err)
	assert.Equal(t, []any{tickets.ReleaseShipped, "2.4.0", draft.NotesDocID}, []any{got.State, got.Name, got.NotesDocID})
	assert.Equal(t, got.State, draft.State, "the answer is the release as stored")
}

// TestReleases_EachReaderListsOnlyTheTicketsTheyMayOpen: a release spanning a project the reader cannot open shows
// them their own subset, with a total that counts only it, while its writer sees every ticket and its pull requests.
func TestReleases_EachReaderListsOnlyTheTicketsTheyMayOpen(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	svc := f.svc.ticketsSvc
	hidden := newTicket(t, f, vault, "Rotate vault keys")
	rel, err := svc.CreateRelease(as(uOwner), pGeneral, "2.4", "")
	require.NoError(t, err)
	for _, id := range []string{f.ticket.ID, hidden.ID} {
		_, err := svc.SetRelease(as(uOwner), id, rel.ID)
		require.NoError(t, err)
	}

	all, total, err := svc.ReleaseTickets(as(uOwner), rel.ID, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, all, 2)
	assert.Equal(t, 7, all[0].PullRequests[0].Number, "each ticket comes with its pull requests")

	mine, total, err := svc.ReleaseTickets(as(uReader), rel.ID, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total, "the total counts only what the reader may open")
	require.Len(t, mine, 1)
	assert.Equal(t, f.ticket.ID, mine[0].Ticket.ID)
	listed, total, err := svc.PageTickets(as(uReader), tickets.TicketFilter{ReleaseID: rel.ID}, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total, "ticket_list's release filter keeps the same set")
	assert.Equal(t, f.ticket.ID, listed[0].ID)

	next, err := svc.CreateRelease(as(uOwner), pGeneral, "2.5", "")
	require.NoError(t, err)
	_, err = svc.SetRelease(as(uWriter), f.ticket.ID, next.ID)
	require.NoError(t, err)
	_, total, err = svc.ReleaseTickets(as(uOwner), rel.ID, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total, "joining another release leaves the first")
	_, err = svc.SetRelease(as(uWriter), f.ticket.ID, "")
	require.NoError(t, err)
	in, err := svc.TicketRelease(as(uWriter), f.ticket.ID)
	require.NoError(t, err)
	assert.Nil(t, in, "an empty release_id takes it out")

	hiddenRelease, err := svc.CreateRelease(as(uOwner), vault, "Vault 1.0", "")
	require.NoError(t, err)
	_, err = svc.SetRelease(as(uOwner), f.ticket.ID, hiddenRelease.ID)
	require.NoError(t, err)
	in, err = svc.TicketRelease(as(uWriter), f.ticket.ID)
	require.NoError(t, err, "a ticket's writer still reads its rail when its release sits in a project hidden from them")
	assert.Nil(t, in)
	_, err = svc.SetRelease(as(uWriter), f.ticket.ID, "")
	require.NoError(t, err, "and takes it out of that release, which needs only write on the ticket")
	in, err = svc.TicketRelease(as(uOwner), f.ticket.ID)
	require.NoError(t, err)
	assert.Nil(t, in)
}

// TestReleases_ListsIntoADocOnlyWhatEveryReaderOfTheDocMayOpen: the listed draft links a ticket, with its pull
// requests, only when everyone who can read the doc may open it, and counts the rest; it is refused while its doc
// exists, even to a drafter who cannot read docs, and can be drafted again once the doc is deleted.
func TestReleases_ListsIntoADocOnlyWhatEveryReaderOfTheDocMayOpen(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	svc := f.svc.ticketsSvc
	hidden := newTicket(t, f, vault, "Rotate vault keys")
	rel, err := svc.CreateRelease(as(uOwner), pGeneral, "2.4", "2026-12-31")
	require.NoError(t, err)
	for _, id := range []string{f.ticket.ID, hidden.ID} {
		_, err := svc.SetRelease(as(uOwner), id, rel.ID)
		require.NoError(t, err)
	}
	read := func(user, docID string) string {
		t.Helper()
		doc, err := f.svc.docsSvc.Get(as(user), docID)
		require.NoError(t, err)
		require.Equal(t, pGeneral, doc.ProjectID)
		notes, err := richtext.ToMarkdown(doc.Body)
		require.NoError(t, err)
		return notes
	}

	_, err = svc.DraftNotes(as(uReader), rel.ID)
	assert.Equal(t, forbidden, outcome(err), "a reader cannot draft")
	// The docs-only roles read every doc of the project but open none of its tickets, so nothing can be listed.
	none, err := svc.DraftNotes(as(uOwner), rel.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, none.LeftOut)
	assert.Equal(t, "2 tickets left out: not everyone who reads this doc can open them.", none.Message)
	notes := read(uEditor, none.NotesDocID)
	assert.NotContains(t, notes, "Login times out")
	assert.NotContains(t, notes, "Rotate vault keys")
	assert.Contains(t, notes, "2 tickets left out")
	_, err = svc.DraftNotes(as(uWriter), rel.ID)
	assert.Equal(t, conflict, outcome(err), "one draft while its doc exists, though the writer cannot read docs")

	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), none.NotesDocID))
	_, err = f.db.Exec(`DELETE FROM workspace_members WHERE user_id IN (?, ?, ?)`, uCloner, uEditor, uCopier)
	require.NoError(t, err)
	byOwner, err := svc.DraftNotes(as(uOwner), rel.ID)
	require.NoError(t, err)
	assert.NotEqual(t, none.NotesDocID, byOwner.NotesDocID, "a deleted draft can be drafted again")
	assert.Equal(t, 1, byOwner.LeftOut, "the owner opens the vault ticket, but the doc's reader cannot")
	_, err = svc.Get(as(uReader), hidden.ID)
	require.Error(t, err, "the reader cannot open the vault ticket")
	notes = read(uReader, byOwner.NotesDocID)
	assert.NotContains(t, notes, "Rotate vault keys", "the doc's reader does not find a title they cannot open")
	assert.Contains(t, notes, "[Login times out](/tickets/"+f.ticket.ID+")", "each ticket links to itself")
	assert.Contains(t, notes, "acme/app\\#7 (open)", "with its pull request and whether it merged")
	assert.Contains(t, notes, "1 ticket left out")
}

// TestReleases_ShippingPublishesReleaseShippedOnce: marking a release shipped writes release.shipped beside
// release.updated, and a later rename does not repeat it.
func TestReleases_ShippingPublishesReleaseShippedOnce(t *testing.T) {
	parallel(t)
	f, _ := subFixture(t)
	svc := f.svc.ticketsSvc
	rel, err := svc.CreateRelease(as(uWriter), pGeneral, "2.4", "")
	require.NoError(t, err)
	_, err = svc.UpdateRelease(as(uWriter), rel.ID, tickets.ReleasePatch{State: ptr(tickets.ReleaseShipped)})
	require.NoError(t, err)
	_, err = svc.UpdateRelease(as(uWriter), rel.ID, tickets.ReleasePatch{Name: ptr("2.4.0")})
	require.NoError(t, err)
	var shipped int
	require.NoError(t, f.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM outbox WHERE topic = ?`, tickets.TopicReleaseShipped).Scan(&shipped))
	assert.Equal(t, 1, shipped)
}

// TestReleases_ATicketMovedToAnotherWorkspaceLeavesItsRelease: a release lists only its own workspace's tickets, so a
// later list never writes a title from elsewhere into its doc; a move inside the workspace keeps the ticket in.
func TestReleases_ATicketMovedToAnotherWorkspaceLeavesItsRelease(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	owner := as(uOwner)
	svc := f.svc.ticketsSvc
	rel, err := svc.CreateRelease(owner, pGeneral, "2.4", "")
	require.NoError(t, err)
	_, err = svc.SetRelease(owner, f.ticket.ID, rel.ID)
	require.NoError(t, err)

	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, f.ticket.ID, vault))
	in, err := svc.TicketRelease(owner, f.ticket.ID)
	require.NoError(t, err)
	require.NotNil(t, in, "a move inside the workspace keeps its release")

	globex, err := f.svc.tenancySvc.Create(owner, uOwner, "Globex")
	require.NoError(t, err)
	shop, err := f.svc.workspaceSvc.Create(owner, globex.ID, "Shop", "SHOP", "")
	require.NoError(t, err)
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, f.ticket.ID, shop.ID))
	in, err = svc.TicketRelease(owner, f.ticket.ID)
	require.NoError(t, err)
	assert.Nil(t, in, "a move to another workspace takes it out")
	_, total, err := svc.ReleaseTickets(owner, rel.ID, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Zero(t, total)
}

// TestReleases_AFrameNamingATicketReachesOnlyItsReaders: a release frame that names a ticket joining or leaving goes
// only to people who may open that ticket too, so its id never reaches the rest.
func TestReleases_AFrameNamingATicketReachesOnlyItsReaders(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	hidden := newTicket(t, f, vault, "Rotate vault keys")
	a := liveAudience{access: f.svc.accessSvc, tickets: f.svc.ticketsSvc, chat: f.svc.chatSvc, deploy: f.svc.deploySvc}
	frame := func(ticketID string) json.RawMessage {
		raw, err := json.Marshal(tickets.ReleaseEvent{Release: tickets.Release{ID: "r-1", ProjectID: pGeneral}, TicketID: ticketID})
		require.NoError(t, err)
		return raw
	}
	assert.True(t, a.allows(as(uReader), tickets.TopicReleaseUpdated, frame(f.ticket.ID)))
	assert.False(t, a.allows(as(uReader), tickets.TopicReleaseUpdated, frame(hidden.ID)), "the reader cannot open the vault ticket")
	assert.True(t, a.allows(as(uOwner), tickets.TopicReleaseUpdated, frame(hidden.ID)))
	assert.True(t, a.allows(as(uReader), tickets.TopicReleaseUpdated, frame("")), "a frame naming no ticket reaches the release's readers")
}
