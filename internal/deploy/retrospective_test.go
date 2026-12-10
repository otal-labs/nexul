package deploy_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// retroDocs is the docs seam in memory: bodies by doc id, the needs every reader holds, and the caller's view of a doc.
type retroDocs struct {
	db       *sql.DB
	bodies   map[string]string
	trashed  map[string]bool
	held     map[deploy.ReaderNeed]bool
	unread   bool
	onCreate func()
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
	d.bodies[docID] = markdown
	return nil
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
		{"stack readers who can't open the ticket", map[deploy.ReaderNeed]bool{stackNeed: true}, 5,
			[]string{"5 timeline lines left out", "**Resolved**", "went down", "KeyError", "## What we change"},
			[]string{"api crashed", "Looking now.", "Investigate a crash", "Raise the limit", "service_down", "/tickets/"}},
		{"readers past the check limit", map[deploy.ReaderNeed]bool{}, 10,
			[]string{"10 timeline lines left out", "No line of this episode is open"},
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

// TestWriteRetrospective_OnePerEpisode refuses an open episode, returns the linked doc to a caller who may read it and
// refuses one who can't without naming it, writes a new one once the old is trashed, and trashes its own doc when
// another writer linked first.
func TestWriteRetrospective_OnePerEpisode(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	docs := newRetroDocs(f.db)
	docs.held = map[deploy.ReaderNeed]bool{stackNeed: true, ticketNeed: true}
	f.svc.SetRetrospectives(docs)

	_, err := f.svc.WriteRetrospective(signedIn(), episodeStack, "o-open", "")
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
