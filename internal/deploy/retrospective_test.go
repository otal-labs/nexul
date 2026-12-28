package deploy_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// retroDocs is the docs seam in memory: bodies by doc id, the needs every reader holds, and the caller's view of a doc.
type retroDocs struct {
	db        *sql.DB
	bodies    map[string]string
	trashed   map[string]bool
	held      map[deploy.ReaderNeed]bool
	unread    bool
	failWrite bool
	onCreate  func()
}

func newRetroDocs(db *sql.DB) *retroDocs {
	return &retroDocs{db: db, bodies: map[string]string{}, trashed: map[string]bool{}, held: map[deploy.ReaderNeed]bool{}}
}

func (d *retroDocs) Create(_ context.Context, _, _, _, markdown string) (string, error) {
	id := "doc-" + string(rune('a'+len(d.bodies)))
	d.bodies[id] = markdown
	if d.onCreate != nil {
		d.onCreate()
	}
	return id, nil
}

func (d *retroDocs) Write(_ context.Context, docID, _, markdown string) error {
	if d.failWrite {
		return errors.New("disk full")
	}
	d.bodies[docID] = markdown
	return nil
}

func (d *retroDocs) Published(_ context.Context, _, folderID string) (bool, error) {
	return folderID == "folder-public", nil
}

func (d *retroDocs) Trash(_ context.Context, docID string) error {
	d.trashed[docID] = true
	return nil
}

func (d *retroDocs) State(_ context.Context, docID string) (bool, bool, error) {
	_, made := d.bodies[docID]
	live := made && !d.trashed[docID]
	return live, live && !d.unread, nil
}

func (d *retroDocs) OpenToReaders(_ context.Context, _, _ string, needs []deploy.ReaderNeed) (map[deploy.ReaderNeed]bool, error) {
	out := map[deploy.ReaderNeed]bool{}
	for _, n := range needs {
		out[n] = d.held[n]
	}
	return out, nil
}

var (
	stackNeed  = deploy.ReaderNeed{ProjectID: "project-general", StackID: episodeStack, Action: permissions.StacksRead}
	deployNeed = deploy.ReaderNeed{ProjectID: "project-general", StackID: episodeStack, Action: permissions.DeploysRead}
	ticketNeed = deploy.ReaderNeed{ProjectID: "project-general", Action: permissions.TicketsRead}
)

// TestWriteRetrospective_HoldsOnlyWhatEveryReaderOpens writes the fixture's resolved outage, whose caller sees ten
// lines, for readers who hold the stack but not the ticket, and for readers who hold nothing (a workspace past the check
// limit): what they can't open stays out and is counted first, runs, the lesson and sends never go in, and stranger
// text stays inside the one fence.
func TestWriteRetrospective_HoldsOnlyWhatEveryReaderOpens(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	_, err := f.db.Exec("UPDATE error_groups SET title = ? WHERE id = 'g-1'", "KeyError ```\n## Injected [x](https://example.com)")
	require.NoError(t, err)

	for _, tc := range []struct {
		name    string
		held    map[deploy.ReaderNeed]bool
		leftOut int
		has     []string
		hasNot  []string
	}{
		{"stack readers who can't read its deploys", map[deploy.ReaderNeed]bool{stackNeed: true, ticketNeed: true}, 3,
			[]string{"3 timeline lines left out", "The stack's deploys are left out", "KeyError", "Looking now."},
			[]string{" deploy ", " suspect "}},
		{"stack readers who can't open the ticket", map[deploy.ReaderNeed]bool{stackNeed: true, deployNeed: true}, 5,
			[]string{"5 timeline lines left out", "**Resolved**", "went down", "KeyError", "## What we change"},
			[]string{"api crashed", "Looking now.", "Investigate a crash", "Raise the limit", "service_down", "/tickets/"}},
		{"readers past the check limit", map[deploy.ReaderNeed]bool{}, 8,
			[]string{"8 timeline lines left out", "No line of this episode is open"},
			[]string{"went down", "KeyError", "UTC,"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.db.Exec("UPDATE service_outages SET retrospective_doc_id = '' WHERE id = 'o-1'")
			require.NoError(t, err)
			docs := newRetroDocs(f.db)
			docs.held = tc.held
			f.svc.SetRetrospectives(docs)

			r, err := f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
			require.NoError(t, err)
			assert.Equal(t, tc.leftOut, r.LeftOut)
			body := docs.bodies[r.DocID]
			assert.True(t, strings.HasPrefix(body, r.Message), "the count is the doc's first line")
			for _, s := range tc.has {
				assert.Contains(t, body, s)
			}
			for _, s := range tc.hasNot {
				assert.NotContains(t, body, s)
			}
			assert.NotContains(t, body, "\n## Injected", "a stranger's heading stays inside the fence")
			assert.Equal(t, strings.Count(body, "```"), strings.Count(body, "```text")*2, "no fence but the timeline's own")
		})
	}
}

// TestWriteRetrospective_OnePerEpisode refuses a token held to projects and an open episode, returns the linked doc to a caller who may read it and
// refuses one who can't without naming it, writes a new one once the old is trashed, and trashes its own doc when
// another writer linked first.
func TestWriteRetrospective_OnePerEpisode(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	docs := newRetroDocs(f.db)
	docs.held = map[deploy.ReaderNeed]bool{stackNeed: true, deployNeed: true, ticketNeed: true}
	f.svc.SetRetrospectives(docs)

	scoped := identity.WithActor(context.Background(), identity.Actor{ID: "alice", Projects: []string{"project-general"}})
	_, err := f.svc.WriteRetrospective(scoped, episodeStack, "o-1", "")
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "a token held to projects is served no stack")
	_, err = f.svc.WriteRetrospective(signedIn(), episodeStack, "o-open", "")
	assert.ErrorIs(t, err, apperrs.ErrConflict, "an open episode")
	assert.Empty(t, docs.bodies, "makes no doc")

	first, err := f.svc.WriteRetrospective(signedIn(), "", "o-1", "")
	require.NoError(t, err)
	assert.Equal(t, 3, first.LeftOut, "only the run, lesson and send stay out when readers hold both sources")
	assert.Contains(t, docs.bodies[first.DocID], "/tickets/ticket-1")

	again, err := f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.Equal(t, deploy.Retrospective{DocID: first.DocID, Existing: true}, *again)
	tl, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.Equal(t, first.DocID, tl.RetrospectiveDocID, "the episode page links it")

	docs.unread = true
	_, err = f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.NotContains(t, err.Error(), first.DocID)
	tl, err = f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.Empty(t, tl.RetrospectiveDocID, "nor links it for them")
	docs.unread = false

	docs.trashed[first.DocID] = true
	tl, err = f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.Empty(t, tl.RetrospectiveDocID, "a trashed doc is no longer linked")
	second, err := f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.NotEqual(t, first.DocID, second.DocID)
	assert.False(t, second.Existing)

	docs.trashed[second.DocID] = true
	docs.onCreate = func() {
		_, err := f.db.Exec("UPDATE service_outages SET retrospective_doc_id = 'doc-other' WHERE id = 'o-1'")
		require.NoError(t, err)
	}
	_, err = f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	require.ErrorIs(t, err, apperrs.ErrConflict, "another writer linked first")
	assert.True(t, docs.trashed["doc-c"], "its own doc goes to the trash")
}

// TestWriteRetrospective_RefusesWhatItCannotWrite walks the ways a write fails before or after its doc exists, a
// published folder among them: nothing is linked, and a doc it made and could not finish goes to the trash.
func TestWriteRetrospective_RefusesWhatItCannotWrite(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	_, err := f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "with no docs wired")

	docs := newRetroDocs(f.db)
	f.svc.SetRetrospectives(docs)
	for _, tc := range []struct {
		name    string
		ctx     context.Context
		gate    episodeGate
		episode string
		want    error
	}{
		{"nobody signed in", context.Background(), episodeGate{}, "o-1", apperrs.ErrUnauthorized},
		{"no such episode", signedIn(), episodeGate{}, "o-nope", apperrs.ErrNotFound},
		{"a caller who can't read the stack", signedIn(), episodeGate{refused: []permissions.Action{permissions.StacksRead}}, "o-1", apperrs.ErrForbidden},
	} {
		f.svc.SetGate(tc.gate)
		_, err := f.svc.WriteRetrospective(tc.ctx, "", tc.episode, "")
		assert.ErrorIs(t, err, tc.want, tc.name)
	}
	f.svc.SetGate(episodeGate{})
	assert.Empty(t, docs.bodies)

	_, err = f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "folder-public")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "a published folder")
	assert.Empty(t, docs.bodies, "makes no doc")

	docs.failWrite = true
	_, err = f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	require.Error(t, err)
	assert.True(t, docs.trashed["doc-a"], "an unfinished doc goes to the trash")
	tl, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.Empty(t, tl.RetrospectiveDocID)

	_, err = f.db.Exec("UPDATE stacks SET project_id = NULL WHERE id = ?", episodeStack)
	require.NoError(t, err)
	_, err = f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "an instance stack has no folder to write into")
}

// TestRetrospectiveRoute_AnswersCreatedThenTheSameDoc holds the HTTP contract: 201 with a new doc, 200 with the one
// written, and 400 for a body that is not JSON.
func TestRetrospectiveRoute_AnswersCreatedThenTheSameDoc(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	f.svc.SetRetrospectives(newRetroDocs(f.db))
	h := deploy.NewHandler(f.svc).Routes()
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(signedIn(), http.MethodPost, "/api/stacks/"+episodeStack+"/episodes/o-1/retrospective", strings.NewReader(body)))
		return rec
	}
	assert.Equal(t, http.StatusBadRequest, post("folder").Code)
	first := post(`{}`)
	assert.Equal(t, http.StatusCreated, first.Code, first.Body.String())
	again := post(`{}`)
	assert.Equal(t, http.StatusOK, again.Code)
	assert.Contains(t, again.Body.String(), `"existing":true`)
}

func TestWriteRetrospective_SaysHowLongAnEpisodeUnderAMinuteTook(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	_, err := f.db.Exec("UPDATE service_outages SET ended_at = started_at + 20 WHERE id = 'o-1'")
	require.NoError(t, err)
	docs := newRetroDocs(f.db)
	docs.held = map[deploy.ReaderNeed]bool{stackNeed: true}
	f.svc.SetRetrospectives(docs)

	r, err := f.svc.WriteRetrospective(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.Contains(t, docs.bodies[r.DocID], " UTC, under a minute\n")
}
