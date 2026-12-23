package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWriteRetrospective_HoldsWhatEveryDocReaderOpens writes an outage's retrospective through the wired services: while
// people who read the folder can open neither the stack nor its tickets, none of its lines go in; once every reader may,
// a retrospective written after the first was trashed holds them, and a second press opens it.
func TestWriteRetrospective_HoldsWhatEveryDocReaderOpens(t *testing.T) {
	t.Parallel()
	f, _, db := newCountedFixtureDB(t)
	c := newEpisodeCase(t, f, db)
	d := f.svc.deploySvc

	_, err := d.WriteRetrospective(signedIn(uWriter), f.stack, c.outage, "")
	assert.Equal(t, notFound, outcome(err), "docs:write without stacks:read")

	first, err := d.WriteRetrospective(signedIn(uOwner), f.stack, c.outage, "")
	require.NoError(t, err)
	assert.Equal(t, 8, first.LeftOut, "the cloner, editor and copier read the folder but neither the stack nor its tickets; its deploys are not counted")
	doc, err := f.svc.docsSvc.Get(as(uOwner), first.DocID)
	require.NoError(t, err)
	assert.NotContains(t, doc.Body, "KeyError")
	assert.NotContains(t, doc.Body, "web crashed")

	for _, u := range []string{uCloner, uEditor, uCopier} {
		require.NoError(t, f.store.WorkspaceMembers.RemoveMember(t.Context(), wsDefault, u))
	}
	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), first.DocID))
	tl, err := d.EpisodeTimeline(signedIn(uOwner), f.stack, c.outage, "")
	require.NoError(t, err)
	assert.Empty(t, tl.RetrospectiveDocID, "trashing the doc unlinks it")

	second, err := d.WriteRetrospective(signedIn(uOwner), f.stack, c.outage, "")
	require.NoError(t, err)
	assert.NotEqual(t, first.DocID, second.DocID)
	assert.Equal(t, 3, second.LeftOut, "the run, the proposed lesson and the send never go in")
	doc, err = f.svc.docsSvc.Get(as(uOwner), second.DocID)
	require.NoError(t, err)
	assert.Contains(t, doc.Body, "KeyError")
	assert.Contains(t, doc.Body, "web crashed")
	assert.NotContains(t, doc.Body, "Raise the memory limit")

	again, err := d.WriteRetrospective(signedIn(uReader), f.stack, c.outage, "")
	require.NoError(t, err)
	assert.True(t, again.Existing)
	assert.Equal(t, second.DocID, again.DocID)
}

// TestWriteRetrospective_RefusesAPublishedFolder holds an incident's raw timeline off the public internet: a published
// folder's readers include anyone, whom no member check counts, so even a publisher is refused and no doc is made.
func TestWriteRetrospective_RefusesAPublishedFolder(t *testing.T) {
	t.Parallel()
	f, _, db := newCountedFixtureDB(t)
	c := newEpisodeCase(t, f, db)
	for _, u := range []string{uCloner, uEditor, uCopier} {
		require.NoError(t, f.store.WorkspaceMembers.RemoveMember(t.Context(), wsDefault, u))
	}
	folder, err := f.svc.docsSvc.CreateFolder(signedIn(uOwner), "project-general", "", "Status")
	require.NoError(t, err)
	_, err = f.svc.docsSvc.PublishFolder(signedIn(uOwner), folder.ID, false)
	require.NoError(t, err)

	_, err = f.svc.deploySvc.WriteRetrospective(signedIn(uOwner), f.stack, c.outage, folder.ID)
	require.Equal(t, invalid, outcome(err), "even a publisher writes it privately first")
	assert.Contains(t, err.Error(), "docs:publish", "the message names the way out")
	var docsIn int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM docs WHERE folder_id = ?`, folder.ID).Scan(&docsIn))
	assert.Zero(t, docsIn, "nothing reached the public folder")
}
