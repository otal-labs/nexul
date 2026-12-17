package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
)

// signedIn is as on the person's own browser session, which deleting a doc for good takes.
func signedIn(userID string) context.Context {
	return withTestMemo(identity.WithActor(context.Background(), identity.Actor{ID: userID, Session: true}))
}

// trashIDs reads a page of docs as their ids, failing t on an error.
func trashIDs(t *testing.T) func([]*docs.DocListItem, int, error) []string {
	return func(items []*docs.DocListItem, _ int, err error) []string {
		t.Helper()
		require.NoError(t, err)
		out := []string{}
		for _, d := range items {
			out = append(out, d.ID)
		}
		return out
	}
}

// TestDocTrash_HidesTheDocEverywhereUntilRestoredWhole walks a deleted doc through every place it showed: gone from
// reads, lists, search, mention chips, its ticket's source and its stack's runbooks, listed in the trash only for who may
// delete it, and back in all of them, links and rules included, once restored.
func TestDocTrash_HidesTheDocEverywhereUntilRestoredWhole(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	d, s := f.svc.deploySvc, f.svc.docsSvc
	paragraphDoc(t, f, "doc-failover", "project-general", "Database failover", "Promote the lantern replica.")
	_, err := d.AddRunbook(as(uOwner), f.stack, "doc-failover")
	require.NoError(t, err)
	tk, err := f.svc.ticketsSvc.Create(as(uOwner), "project-general", "Automate failover", "", "doc-failover", "")
	require.NoError(t, err)
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-failover", uEditor, grant("docs:delete"), nil))

	assert.Equal(t, forbidden, outcome(s.Delete(as(uReader), "doc-failover")), "a reader may not delete")
	require.NoError(t, s.Delete(as(uOwner), "doc-failover"))

	_, err = s.Get(as(uOwner), "doc-failover")
	assert.Equal(t, notFound, outcome(err), "even its owner reads it as gone")
	listed, _, err := s.PageDocs(as(uOwner), docs.DocFilter{ProjectID: "project-general", IncludeArchived: true}, paging.Window{})
	require.NoError(t, err)
	assert.NotContains(t, trashIDs(t)(listed, 0, nil), "doc-failover", "the docs list leaves it out")
	hits, err := s.Search(as(uOwner), "lantern", 10)
	require.NoError(t, err)
	assert.Empty(t, hits, "search leaves it out")
	found, err := f.svc.mentionsSvc.Search(as(uOwner), "lantern", wsDefault, 10)
	require.NoError(t, err)
	assert.Empty(t, found, "the @ picker leaves it out")
	chips, err := f.svc.mentionsSvc.Resolve(as(uOwner), wsDefault, []mentions.Ref{{Type: "doc", ID: "doc-failover"}})
	require.NoError(t, err)
	assert.Empty(t, chips, "a chip falls back to its own label, never the trashed title")
	assert.NotContains(t, runbookIDs(t)(d.Runbooks(as(uOwner), f.stack, false)), "doc-failover", "no runbook while trashed")
	_, err = f.svc.ticketsSvc.Create(as(uOwner), "project-general", "Test failover", "", "doc-failover", "")
	assert.Equal(t, notFound, outcome(err), "no ticket can be filed from it")
	_, err = f.svc.ticketsSvc.ReportDoc(as(uOwner), tickets.DocReport{DocID: "doc-failover", Text: "Step 2 is wrong"})
	assert.Equal(t, notFound, outcome(err), "nor feedback reported on it")

	assert.Equal(t, []string{"doc-failover"}, trashIDs(t)(s.PageDocs(as(uOwner), docs.DocFilter{Trash: true}, paging.Window{})))
	assert.Equal(t, []string{"doc-failover"}, trashIDs(t)(s.PageDocs(as(uEditor), docs.DocFilter{Trash: true}, paging.Window{})), "a rule granting delete shows it")
	assert.Empty(t, trashIDs(t)(s.PageDocs(as(uReader), docs.DocFilter{Trash: true}, paging.Window{})), "a reader never sees the trash")
	_, err = s.RestoreFromTrash(as(uReader), "doc-failover")
	assert.Equal(t, notFound, outcome(err), "nor restores from it")
	assert.Equal(t, notFound, outcome(s.Purge(identitytest.OwnDevice(signedIn(uReader)), "doc-failover")), "nor purges it")
	trash, _, err := s.PageDocs(as(uOwner), docs.DocFilter{Trash: true}, paging.Window{})
	require.NoError(t, err)
	assert.Equal(t, uOwner, trash[0].DeletedBy)
	assert.False(t, trash[0].CanOpen, "nothing in the trash opens")
	assert.Equal(t, trash[0].DeletedAt.Add(docs.TrashRetention), *trash[0].PurgeAt)

	restored, err := s.RestoreFromTrash(as(uEditor), "doc-failover")
	require.NoError(t, err)
	assert.False(t, restored.FolderGone)
	got, err := s.Get(as(uReader), "doc-failover")
	require.NoError(t, err)
	assert.Equal(t, restored.FolderID, got.FolderID, "back in its folder")
	assert.Contains(t, runbookIDs(t)(d.Runbooks(as(uOwner), f.stack, false)), "doc-failover", "its runbook link is back")
	back, err := f.svc.ticketsSvc.Get(as(uOwner), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, "doc-failover", back.DocID, "its ticket still names it")
	assert.Empty(t, trashIDs(t)(s.PageDocs(as(uOwner), docs.DocFilter{Trash: true}, paging.Window{})))
}

// TestDocTrash_RestoreIntoADeletedFolder_LandsInTheDefaultFolderAndSaysSo is the one restore that cannot put the doc
// back where it was.
func TestDocTrash_RestoreIntoADeletedFolder_LandsInTheDefaultFolderAndSaysSo(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s := f.svc.docsSvc
	folder, err := s.CreateFolder(as(uOwner), "project-general", "", "Runbooks")
	require.NoError(t, err)
	doc, err := s.CreateInFolder(as(uOwner), "project-general", folder.ID, "Restart order", "")
	require.NoError(t, err)
	require.NoError(t, s.Delete(as(uOwner), doc.ID))
	require.NoError(t, s.DeleteFolder(as(uOwner), folder.ID))

	restored, err := s.RestoreFromTrash(as(uOwner), doc.ID)
	require.NoError(t, err)
	assert.True(t, restored.FolderGone)
	main, err := f.store.Docs.DefaultFolder(context.Background(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, main.ID, restored.FolderID)
}

// TestDocTrash_TheDailySweepPurgesOnlyDocsPastTheirThirtyDays counts the rows the retention sweep leaves: a doc trashed
// 31 days ago goes with its versions and leaves its ticket with no source; one trashed today and a live one stay.
func TestDocTrash_TheDailySweepPurgesOnlyDocsPastTheirThirtyDays(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	s := f.svc.docsSvc
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		require.NoError(t, f.db.QueryRow(query, args...).Scan(&n))
		return n
	}
	old, err := s.Create(as(uOwner), "project-general", "Old plan", "")
	require.NoError(t, err)
	recent, err := s.Create(as(uOwner), "project-general", "Recent plan", "")
	require.NoError(t, err)
	tk, err := f.svc.ticketsSvc.Create(as(uOwner), "project-general", "Build the old plan", "", old.ID, "")
	require.NoError(t, err)
	require.NoError(t, s.Delete(as(uOwner), old.ID))
	require.NoError(t, s.Delete(as(uOwner), recent.ID))
	_, err = f.db.Exec(`UPDATE docs SET deleted_at = ? WHERE id = ?`, time.Now().Add(-31*24*time.Hour).Unix(), old.ID)
	require.NoError(t, err)
	docsBefore := count(`SELECT COUNT(*) FROM docs`)

	_, err = f.svc.integrationsSvc.PurgeEvents(t.Context())
	require.NoError(t, err)

	assert.Equal(t, docsBefore-1, count(`SELECT COUNT(*) FROM docs`), "exactly one doc purged")
	assert.Zero(t, count(`SELECT COUNT(*) FROM docs WHERE id = ?`, old.ID))
	assert.Zero(t, count(`SELECT COUNT(*) FROM doc_versions WHERE doc_id = ?`, old.ID), "its versions go with it")
	assert.Zero(t, count(`SELECT COUNT(*) FROM permission_overwrites WHERE resource_type = 'doc' AND resource_id = ?`, old.ID), "and its rules")
	assert.Equal(t, 1, count(`SELECT COUNT(*) FROM docs WHERE id = ? AND deleted_at IS NOT NULL`, recent.ID), "a doc trashed today stays")
	assert.Equal(t, 1, count(`SELECT COUNT(*) FROM tickets WHERE id = ? AND doc_id IS NULL`, tk.ID), "the ticket stays, with no source")
	assert.Equal(t, 1, count(`SELECT COUNT(*) FROM outbox WHERE topic = 'doc.deleted' AND json_extract(CAST(payload AS TEXT), '$.id') = ?`, old.ID))
}

// TestDocTrash_ARunsTrailAndQueueLeaveWithTheDoc holds the second access path, HasPermission, to the trash: a reader whose
// rule lets them read a doc's runs, questions and answers included, reads none of them once it is trashed.
func TestDocTrash_ARunsTrailAndQueueLeaveWithTheDoc(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	paragraphDoc(t, f, "doc-plan", "project-general", "Launch plan", "Ship on Friday.")
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-plan", uReader, grant("docs:thread"), nil))
	require.NoError(t, f.store.PlayTrails.CreateTrail(ctx, &plays.Trail{
		ID: "tr-plan", WorkspaceID: wsDefault, PlayID: "play-1", PlayLabel: "Clarify", TargetType: plays.TargetDoc, TargetID: "doc-plan",
		ProjectID: pGeneral, StarterID: uReader, Via: plays.ViaWeb, State: plays.TrailDone, StartedAt: time.Now(), Activity: []plays.ActivityEntry{},
	}))
	runner := plays.NewRunner(plays.RunnerConfig{Plays: f.store.Plays, Trails: f.store.PlayTrails, Queue: f.store.PlayQueue, Facts: playsFacts{store: f.store}, Perm: f.svc.accessSvc})
	list, err := runner.ListTrails(as(uReader), plays.TargetDoc, "doc-plan", "")
	require.NoError(t, err)
	require.Len(t, list, 1, "the rule reaches the run while the doc is live")

	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), "doc-plan"))

	list, _ = runner.ListTrails(as(uReader), plays.TargetDoc, "doc-plan", "") //nolint:errcheck // a refusal hides the run as well as an empty list
	assert.Empty(t, list, "no run of a trashed doc")
	_, err = runner.GetTrail(as(uReader), "tr-plan")
	assert.Error(t, err, "nor one read by its id")
	_, err = runner.GetQueue(as(uReader), plays.TargetDoc, "doc-plan")
	assert.Error(t, err, "nor its queue")
	assert.False(t, f.svc.accessSvc.HasPermission(ctx, uReader, wsDefault, "docs:thread", "doc", "doc-plan"))
	assert.False(t, f.svc.accessSvc.HasPermission(ctx, uOwner, wsDefault, "docs:read", "doc", "doc-plan"), "not even for the Owner")
	assert.True(t, f.svc.accessSvc.HasPermission(ctx, uOwner, wsDefault, "docs:delete", "doc", "doc-plan"), "who may delete it still finds it in the trash")
}
