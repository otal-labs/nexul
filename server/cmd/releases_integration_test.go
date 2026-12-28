package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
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
		notes := richtext.ToMarkdown(doc.Body)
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

// TestReleases_NotesAreDraftedOnlyFromWhatEveryReaderOfTheDocMayOpen: a run drafting the notes is handed, and held to, the
// projects all the doc's readers may open, as they stand when it starts; a doc of no release and a locked one start none.
func TestReleases_NotesAreDraftedOnlyFromWhatEveryReaderOfTheDocMayOpen(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	svc := f.svc.ticketsSvc
	notes := playsReleaseNotes{tickets: svc, docs: f.svc.docsSvc}
	hidden := newTicket(t, f, vault, "Rotate vault keys")
	_, err := f.db.Exec(`DELETE FROM workspace_members WHERE user_id IN (?, ?, ?)`, uCloner, uEditor, uCopier)
	require.NoError(t, err)
	rel, err := svc.CreateRelease(as(uOwner), pGeneral, "2.4", "")
	require.NoError(t, err)
	_, err = svc.SetRelease(as(uOwner), hidden.ID, rel.ID)
	require.NoError(t, err)
	draft, err := svc.DraftNotes(as(uOwner), rel.ID)
	require.NoError(t, err)

	_, err = notes.NotesSource(as(uOwner), draft.NotesDocID)
	assert.Equal(t, conflict, outcome(err), "only a hidden ticket is in it, so there is nothing to write from")
	_, err = notes.NotesSource(as(uOwner), "no-doc")
	assert.Equal(t, notFound, outcome(err))

	_, err = svc.SetRelease(as(uOwner), f.ticket.ID, rel.ID)
	require.NoError(t, err)
	got, err := notes.NotesSource(as(uOwner), draft.NotesDocID)
	require.NoError(t, err, "a ticket that joined after the doc was listed is in")
	assert.Equal(t, []string{pGeneral}, got.ProjectIDs, "the run's token cannot open the vault")
	assert.Contains(t, got.Listing, "Release: 2.4")
	assert.Contains(t, got.Listing, "[Login times out](/tickets/"+f.ticket.ID+")")
	assert.NotContains(t, got.Listing, "Rotate vault keys")
	assert.Contains(t, got.Listing, "1 ticket left out")
	_, err = notes.NotesSource(as(uReader), draft.NotesDocID)
	assert.Equal(t, forbidden, outcome(err), "someone who can't change the release can't draft its notes")

	_, err = f.svc.docsSvc.Lock(as(uOwner), draft.NotesDocID)
	require.NoError(t, err)
	_, err = notes.NotesSource(as(uOwner), draft.NotesDocID)
	assert.ErrorContains(t, err, "unlock it")
}

// TestReleases_DeletingOneLeavesItsTicketsAndItsDoc: only someone who may delete tickets there deletes a release.
func TestReleases_DeletingOneLeavesItsTicketsAndItsDoc(t *testing.T) {
	parallel(t)
	f, _ := subFixture(t)
	svc := f.svc.ticketsSvc
	rel, err := svc.CreateRelease(as(uOwner), pGeneral, "2.4", "")
	require.NoError(t, err)
	_, err = svc.SetRelease(as(uOwner), f.ticket.ID, rel.ID)
	require.NoError(t, err)
	draft, err := svc.DraftNotes(as(uOwner), rel.ID)
	require.NoError(t, err)

	assert.Equal(t, forbidden, outcome(svc.DeleteRelease(as(uReader), rel.ID)))
	require.NoError(t, svc.DeleteRelease(as(uOwner), rel.ID))
	assert.Equal(t, notFound, outcome(svc.DeleteRelease(as(uOwner), rel.ID)), "it is gone")

	kept, err := svc.Get(as(uOwner), f.ticket.ID)
	require.NoError(t, err)
	assert.Equal(t, f.ticket.Status, kept.Status)
	in, err := svc.TicketRelease(as(uOwner), f.ticket.ID)
	require.NoError(t, err)
	assert.Nil(t, in)
	_, err = f.svc.docsSvc.Get(as(uOwner), draft.NotesDocID)
	assert.NoError(t, err, "its doc stays")
	var deleted int
	require.NoError(t, f.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM outbox WHERE topic = ?`, tickets.TopicReleaseDeleted).Scan(&deleted))
	assert.Equal(t, 1, deleted)
}

// notesRunOn stores a run of the workspace's built-in play key, "" for a play since deleted, and returns the context its
// token calls with.
func notesRunOn(t *testing.T, f permFixture, trailID, docID, key string) context.Context {
	t.Helper()
	playID := "deleted"
	if key != "" {
		require.NoError(t, f.db.QueryRow(`SELECT id FROM plays WHERE workspace_id = 'workspace-default' AND builtin_key = ?`, key).Scan(&playID))
	}
	_, err := f.db.Exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at)
VALUES (?, 'workspace-default', ?, 'Notes', 'doc', ?, ?, ?, 'web', 'running', 1)`, trailID, playID, docID, pGeneral, uOwner)
	require.NoError(t, err)
	return withTestMemo(identity.WithActor(context.Background(), identity.Actor{ID: uOwner, MCP: true, Run: true, Trail: trailID, Toolset: "tickets_docs"}))
}

// TestReleases_NotesNeverReachAPublicDoc: what a notes run writes comes from tickets the public cannot open and may hold a
// stranger's words, so it starts on no doc anyone can open, and a doc published while it runs refuses its save.
func TestReleases_NotesNeverReachAPublicDoc(t *testing.T) {
	parallel(t)
	for _, tt := range []struct {
		name    string
		publish func(t *testing.T, f permFixture, docID string)
	}{
		{"a live share link", func(t *testing.T, f permFixture, docID string) {
			_, err := f.svc.docsSvc.CreateShareLink(identitytest.OwnDevice(signedIn(uOwner)), docID, 0)
			require.NoError(t, err)
		}},
		{"a published folder", func(t *testing.T, f permFixture, docID string) {
			folder, err := f.svc.docsSvc.CreateFolder(signedIn(uOwner), pGeneral, "", "Site")
			require.NoError(t, err)
			_, err = f.svc.docsSvc.MoveToFolder(signedIn(uOwner), docID, folder.ID)
			require.NoError(t, err)
			_, err = f.svc.docsSvc.PublishFolder(signedIn(uOwner), folder.ID, false)
			require.NoError(t, err)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, _ := subFixture(t)
			migrated.PlantsBrokenRows(t) // three runs going on one doc, one of each kind
			_, err := f.db.Exec(`DELETE FROM workspace_members WHERE user_id IN (?, ?, ?)`, uCloner, uEditor, uCopier)
			require.NoError(t, err)
			svc, docsSvc := f.svc.ticketsSvc, f.svc.docsSvc
			rel, err := svc.CreateRelease(as(uOwner), pGeneral, "2.4", "")
			require.NoError(t, err)
			_, err = svc.SetRelease(as(uOwner), f.ticket.ID, rel.ID)
			require.NoError(t, err)
			draft, err := svc.DraftNotes(as(uOwner), rel.ID)
			require.NoError(t, err)
			docID := draft.NotesDocID
			run, other, gone := notesRunOn(t, f, "run-notes", docID, plays.DraftNotesKey), notesRunOn(t, f, "run-other", docID, plays.UpdateDocKey), notesRunOn(t, f, "run-gone", docID, "")
			_, err = docsSvc.Update(run, docID, "2.4", "First draft.")
			require.NoError(t, err, "a private doc takes the notes")

			tt.publish(t, f, docID)

			_, err = playsReleaseNotes{tickets: svc, docs: docsSvc}.NotesSource(as(uOwner), docID)
			require.Equal(t, conflict, outcome(err), "refused at the press")
			assert.ErrorContains(t, err, "anyone")
			for name, ctx := range map[string]context.Context{"the run": run, "a run whose play was deleted": gone} {
				_, err = docsSvc.Update(ctx, docID, "2.4", "Words nobody read.")
				require.Equal(t, conflict, outcome(err), "%s: refused at the save", name)
				assert.ErrorContains(t, err, "put the notes in your reply", name)
			}
			_, err = docsSvc.RestoreVersion(run, docID, 1)
			assert.Equal(t, conflict, outcome(err), "restoring a version saves too")
			doc, err := docsSvc.Get(as(uOwner), docID)
			require.NoError(t, err)
			assert.Contains(t, doc.Body, "First draft.")
			_, err = docsSvc.Update(other, docID, "2.4", "By another run.")
			assert.NoError(t, err, "every other run and person saves as before")
		})
	}
}

// TestReleases_ANotesRunPublishesNothingItWrote: it cannot save privately and then make the doc public, though its person may.
func TestReleases_ANotesRunPublishesNothingItWrote(t *testing.T) {
	parallel(t)
	f, _ := subFixture(t)
	docsSvc := f.svc.docsSvc
	doc, err := docsSvc.Create(as(uOwner), pGeneral, "2.4", "Private.")
	require.NoError(t, err)
	folder, err := docsSvc.CreateFolder(signedIn(uOwner), pGeneral, "", "Site")
	require.NoError(t, err)
	_, err = docsSvc.PublishFolder(signedIn(uOwner), folder.ID, false)
	require.NoError(t, err)
	run := notesRunOn(t, f, "run-notes", doc.ID, plays.DraftNotesKey)

	_, err = docsSvc.MoveToFolder(run, doc.ID, folder.ID)
	assert.Equal(t, forbidden, outcome(err), "moving it into a published folder")
	_, err = docsSvc.CreateInFolder(run, pGeneral, folder.ID, "Notes", "Words nobody read.")
	assert.Equal(t, forbidden, outcome(err), "writing a new doc there")
	_, err = docsSvc.MoveToFolder(as(uOwner), doc.ID, folder.ID)
	assert.NoError(t, err, "its person may")
}

// TestReleases_NotesAreRefusedWhenTheDocsProjectIsNotOpenToEveryReader: the run's token must reach the doc's own project, so
// when a reader of the doc cannot open tickets there no run starts, though another project's tickets are open to them all.
func TestReleases_NotesAreRefusedWhenTheDocsProjectIsNotOpenToEveryReader(t *testing.T) {
	parallel(t)
	f, shop := subFixture(t)
	svc := f.svc.ticketsSvc
	rel, err := svc.CreateRelease(as(uOwner), pGeneral, "2.4", "")
	require.NoError(t, err)
	_, err = svc.SetRelease(as(uOwner), newTicket(t, f, shop, "Checkout is faster").ID, rel.ID)
	require.NoError(t, err)
	draft, err := svc.DraftNotes(as(uOwner), rel.ID)
	require.NoError(t, err)
	svc.SetReleases(f.store.Tickets, onlyOpen{project: shop})

	_, _, err = svc.NotesSource(as(uOwner), draft.NotesDocID)
	require.Equal(t, conflict, outcome(err))
	assert.ErrorContains(t, err, "can't open the tickets of its project")
}

// onlyOpen answers that every reader of a doc may open one project's tickets and no other's.
type onlyOpen struct {
	tickets.NotesDocs
	project string
}

func (o onlyOpen) OpenToReaders(_ context.Context, _, _ string, projectIDs []string) (map[string]bool, error) {
	open := map[string]bool{}
	for _, id := range projectIDs {
		open[id] = id == o.project
	}
	return open, nil
}

// The name is not unique, so an agent that is not told of the release it made makes a second one.
func TestReleaseUpdate_ANewReleaseWithAStateItCannotHave_SaysItWasCreated(t *testing.T) {
	parallel(t)
	c, _ := newPrivacyCast(t)
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	text, failed := toolText(t, c.h, c.owner, "release_update", `{"project_id":"`+project+`","name":"2.4","state":"done"}`)
	require.True(t, failed)
	got := toolJSON(t, c.h, c.owner, "project_get", `{"id":"`+project+`"}`)["releases"].([]any)
	require.Len(t, got, 1)
	assert.Contains(t, text, "release "+got[0].(map[string]any)["id"].(string)+" was created")
}
