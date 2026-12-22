package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestRetrospectiveRun_ReachesOnlyItsDocAndFilesWhatAPersonApproves drives the token a retrospective run is minted over
// the real MCP endpoint: every way past its doc is refused, and a ticket exists only once its person approves that call,
// blocked by the crash ticket it named.
func TestRetrospectiveRun_ReachesOnlyItsDocAndFilesWhatAPersonApproves(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	project := toolJSON(t, c.h, c.plain, "project_create", `{"workspace_id":"workspace-default","name":"Acme","prefix":"ACM"}`)["id"].(string)
	doc := toolJSON(t, c.h, c.plain, "doc_create", `{"project_id":"`+project+`","title":"Retrospective","body":"## What happened"}`)["id"].(string)
	other := toolJSON(t, c.h, c.plain, "doc_create", `{"project_id":"`+project+`","title":"Other","body":"Other"}`)["id"].(string)
	crash := toolJSON(t, c.h, c.plain, "ticket_create", `{"project_id":"`+project+`","title":"web crashed"}`)["id"].(string)

	held := eventbus.WithHeldTo(t.Context(), []string{eventbus.HeldDoc + doc, eventbus.HeldProject + project, "ticket_create"})
	run, _, err := c.svc.authSvc.MintRunPAT(held, "u-alice", "run", "", time.Now().Add(time.Hour), mcptool.ToolsetTicketsDocs)
	require.NoError(t, err)

	for _, tt := range []struct{ name, tool, args string }{
		{"another doc read", "doc_get", `{"id":"` + other + `"}`},
		{"another doc written", "doc_update", `{"id":"` + other + `","edits":[{"find":"Other","replace":"x"}]}`},
		{"another doc under a second spelling", "doc_update", `{"id":"` + doc + `","ID":"` + other + `","edits":[]}`},
		{"its doc archived", "doc_update", `{"id":"` + doc + `","archived":true}`},
		{"its doc's whole body replaced", "doc_update", `{"id":"` + doc + `","body":"gone"}`},
		{"a new doc", "doc_create", `{"project_id":"` + project + `","title":"x"}`},
		{"a ticket read", "ticket_get", `{"id":"` + crash + `"}`},
		{"a ticket changed", "ticket_update", `{"id":"` + crash + `","title":"x"}`},
		{"many tickets on one approval", "ticket_create", `{"project_id":"` + project + `","tickets":[{"title":"a"},{"title":"b"}]}`},
		{"memories", "memory_list", `{"project_id":"` + project + `"}`},
	} {
		text, failed := c.call(t, c.h, run, tt.tool, tt.args)
		assert.True(t, failed, "%s: %s", tt.name, text)
		assert.Contains(t, text, "run", tt.name)
	}

	text, failed := c.call(t, c.h, run, "doc_update", `{"id":"`+doc+`","edits":[{"find":"## What happened","replace":"## What happened\n\nweb was down."}]}`)
	require.False(t, failed, text)

	file := `{"project_id":"` + project + `","title":"Raise the memory limit","body":"Give web 1 GB.","doc_id":"` + doc + `","blocker_ids":["ACM-1"]}`
	count := func() (n int) {
		require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM tickets WHERE title = 'Raise the memory limit'`).Scan(&n))
		return n
	}
	_, failed = c.call(t, c.h, run, "ticket_create", file)
	assert.True(t, failed, "it waits on its person")
	assert.Zero(t, count())

	var approval string
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT id FROM tool_approvals WHERE tool = 'ticket_create' AND status = 'pending'`).Scan(&approval))
	rec := callAPI(t, c.h, http.MethodPost, "/api/auth/approvals/"+approval+"/approve", c.session, `{}`)
	require.Less(t, rec.Code, 300, rec.Body.String())
	text, failed = c.call(t, c.h, run, "ticket_create", file)
	require.False(t, failed, text)
	assert.Equal(t, 1, count())
	var blocker string
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT l.target_id FROM ticket_links l JOIN tickets t ON t.id = l.ticket_id
		WHERE t.title = 'Raise the memory limit' AND l.kind = 'blocked_by'`).Scan(&blocker))
	assert.Equal(t, crash, blocker)
}

// TestRetrospectives_OnlyAnEpisodesDocItsCallerMayWriteIsDraftedIn: any other doc, a locked one, one in a published
// folder and a reader's press are refused before a run spends a turn.
func TestRetrospectives_OnlyAnEpisodesDocItsCallerMayWriteIsDraftedIn(t *testing.T) {
	t.Parallel()
	f, _, db := newCountedFixtureDB(t)
	c := newEpisodeCase(t, f, db)
	retros := playsRetrospectives{deploy: f.svc.deploySvc, docs: f.svc.docsSvc, access: f.svc.accessSvc}
	for _, u := range []string{uCloner, uEditor, uCopier} {
		require.NoError(t, f.store.WorkspaceMembers.RemoveMember(t.Context(), wsDefault, u))
	}
	written, err := f.svc.deploySvc.WriteRetrospective(signedIn(uOwner), f.stack, c.outage, "")
	require.NoError(t, err)

	got, err := retros.Retrospective(as(uOwner), written.DocID)
	require.NoError(t, err)
	assert.Equal(t, "project-general", got.ProjectID)
	assert.Contains(t, got.Text, "crash ticket [")
	assert.Contains(t, got.Text, deploy.LineOpened)

	plain, err := f.svc.docsSvc.Create(as(uOwner), "project-general", "Retrospective: by hand", "")
	require.NoError(t, err)
	_, err = retros.Retrospective(as(uOwner), plain.ID)
	assert.Equal(t, notFound, outcome(err), "a title does not make one")
	_, err = retros.Retrospective(as(uReader), written.DocID)
	assert.Equal(t, forbidden, outcome(err))

	_, err = f.svc.docsSvc.Lock(as(uOwner), written.DocID)
	require.NoError(t, err)
	_, err = retros.Retrospective(as(uOwner), written.DocID)
	assert.ErrorContains(t, err, "unlock it")
}

// TestRetrospectives_DraftsNeverReachAPublicDoc: an incident's timeline may hold a stranger's words and private tickets', so
// no run starts drafting in a doc anyone can open, and a doc made public while one works refuses its save (ADR 0342).
func TestRetrospectives_DraftsNeverReachAPublicDoc(t *testing.T) {
	t.Parallel()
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
			f, _, db := newCountedFixtureDB(t)
			c := newEpisodeCase(t, f, db)
			written, err := f.svc.deploySvc.WriteRetrospective(signedIn(uOwner), f.stack, c.outage, "")
			require.NoError(t, err)
			docsSvc := f.svc.docsSvc
			run := notesRunOn(t, f, "run-retro", written.DocID, plays.DraftRetrospectiveKey)
			_, err = docsSvc.Update(run, written.DocID, "Retrospective", "First draft.")
			require.NoError(t, err, "a private doc takes the draft")

			tt.publish(t, f, written.DocID)

			_, err = docsSvc.Update(run, written.DocID, "Retrospective", "Words nobody read.")
			assert.Equal(t, conflict, outcome(err), "refused at the save")
			_, err = playsRetrospectives{deploy: f.svc.deploySvc, docs: docsSvc, access: f.svc.accessSvc}.Retrospective(as(uOwner), written.DocID)
			assert.Equal(t, conflict, outcome(err), "refused at the press")
			doc, err := docsSvc.Get(as(uOwner), written.DocID)
			require.NoError(t, err)
			assert.Contains(t, doc.Body, "First draft.")
		})
	}
}
