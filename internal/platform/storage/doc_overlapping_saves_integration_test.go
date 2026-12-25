package storage_test

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// readThen runs meanwhile right after the countdown-th read of a doc: the instant someone else's save lands.
type readThen struct {
	docs.Repo
	countdown int
	meanwhile func()
}

func (r *readThen) GetByID(ctx context.Context, id string) (*docs.Doc, error) {
	d, err := r.Repo.GetByID(ctx, id)
	r.countdown--
	// Once the interrupted save has written, a save landing now is simply the later one.
	if r.countdown == 0 && d.Version == 2 {
		r.meanwhile()
	}
	return d, err
}

type overlapFixture struct {
	db *sql.DB
	// slow is the service whose saves repo interrupts; quick is anyone else's.
	repo        *readThen
	slow, quick *docs.Service
	access      *access.Service
}

func newOverlapFixture(t *testing.T) overlapFixture {
	t.Helper()
	db := newDB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	accessSvc := access.NewService(s.Access, realUsers{s.Users})
	seedUser(t, s, "alice", "alice")
	joinDefaultWorkspace(t, s, accessSvc, "alice")
	repo := &readThen{Repo: s.Docs}
	return overlapFixture{db: db, repo: repo, slow: docs.NewService(repo, accessSvc, nil), quick: docs.NewService(s.Docs, accessSvc, nil), access: accessSvc}
}

// newDoc files a doc whose version 1 reads "Draft" and "old: first", and version 2 "Spec" and "first".
func (f overlapFixture) newDoc(t *testing.T) string {
	t.Helper()
	doc, err := f.quick.Create(actor("alice"), "project-general", "Draft", "old: first")
	require.NoError(t, err)
	_, err = f.quick.Update(actor("alice"), doc.ID, "Spec", "first")
	require.NoError(t, err)
	return doc.ID
}

// TestDocSaves_OneLandingInsideAnother_KeepBoth lands every kind of save after each read every other one makes.
func TestDocSaves_OneLandingInsideAnother_KeepBoth(t *testing.T) {
	ctx := actor("alice")
	byTool := func(fields string) func(*testing.T, *docs.Service, string) {
		return func(t *testing.T, s *docs.Service, id string) {
			callDocTool(t, s, "doc_update", fmt.Sprintf(`{"id":%q,%s}`, id, fields))
		}
	}
	saves := map[string]struct {
		run         func(t *testing.T, s *docs.Service, id string)
		title, body string
	}{
		"live commit": {body: "typed live", run: func(t *testing.T, s *docs.Service, id string) {
			require.NoError(t, live(s.CommitCollab(ctx, id, "", "typed live: first")))
		}},
		"live commit with a title": {title: "Retitled", body: "typed under it", run: func(t *testing.T, s *docs.Service, id string) {
			require.NoError(t, live(s.CommitCollab(ctx, id, "Retitled", "typed under it: first")))
		}},
		"rename": {title: "Renamed", run: func(t *testing.T, s *docs.Service, id string) {
			_, err := s.Update(ctx, id, "Renamed", "first")
			require.NoError(t, err)
		}},
		"doc_update title": {title: "Renamed by tool", run: byTool(`"title":"Renamed by tool"`)},
		"doc_update body":  {body: "written by tool", run: byTool(`"body":"written by tool: first"`)},
		"doc_update edits": {body: "first, edited", run: byTool(`"edits":[{"find":"first","replace":"first, edited"}]`)},
		"restored version": {title: "Draft", body: "old", run: func(t *testing.T, s *docs.Service, id string) {
			_, err := s.RestoreVersion(ctx, id, 1)
			require.NoError(t, err)
		}},
		"named version": {run: func(t *testing.T, s *docs.Service, id string) {
			_, err := s.CreateNamedVersion(ctx, id, "Milestone")
			require.NoError(t, err)
		}},
	}
	f := newOverlapFixture(t)
	for outer, slow := range saves {
		for inner, quick := range saves {
			t.Run(inner+" inside "+outer, func(t *testing.T) {
				for read := 1; ; read++ {
					id, landed := f.newDoc(t), false
					f.repo.countdown, f.repo.meanwhile = read, func() { landed = true; quick.run(t, f.quick, id) }
					slow.run(t, f.slow, id)
					if !landed {
						require.Greater(t, read, 1, "the save read nothing, so nothing landed inside it")
						return
					}

					got, err := f.quick.Get(ctx, id)
					require.NoError(t, err)
					assert.Equal(t, cmp.Or(slow.title, quick.title, "Spec"), got.Title, "after read %d", read)
					assert.Contains(t, got.Body, cmp.Or(slow.body, quick.body, "first"), "after read %d", read)
					if outer == "doc_update edits" {
						assert.Contains(t, got.Body, quick.body, "edits apply to the text that landed, after read %d", read)
					}
					assert.Equal(t, 4, got.Version, "each save takes a number of its own, after read %d", read)
					require.NoError(t, f.quick.CommitSitting(ctx, id, []string{"alice"}), "the sitting's version is lost")
					_, err = f.quick.Update(ctx, id, "Next", "next save")
					require.NoError(t, err)
				}
			})
		}
	}
	broken, err := storage.CheckInvariants(t.Context(), f.db, true)
	require.NoError(t, err)
	assert.Empty(t, broken)
}

func TestDocRestore_OfTheTextItHasWhileSomeoneTypes_NamesNoVersion(t *testing.T) {
	f := newOverlapFixture(t)
	ctx, id := actor("alice"), f.newDoc(t)
	f.repo.countdown, f.repo.meanwhile = 1, func() { require.NoError(t, live(f.quick.CommitCollab(ctx, id, "", "typed live"))) }
	_, err := f.slow.RestoreVersion(ctx, id, 2)
	require.NoError(t, err)

	hist, err := f.quick.History(ctx, id)
	require.NoError(t, err)
	assert.Nil(t, hist.Versions[0].RestoredFrom, "it holds the typed text, not version 2's")
}

// TestDocSaves_WithTheCounterBehindItsVersions_CatchUp covers docs an earlier release left numbered behind their history.
func TestDocSaves_WithTheCounterBehindItsVersions_CatchUp(t *testing.T) {
	f := newOverlapFixture(t)
	ctx := actor("alice")
	saves := map[string]func(t *testing.T, id string){
		"update": func(t *testing.T, id string) {
			_, err := f.quick.Update(ctx, id, "Spec", "saved again")
			require.NoError(t, err)
		},
		"doc_update edits": func(t *testing.T, id string) {
			callDocTool(t, f.quick, "doc_update", fmt.Sprintf(`{"id":%q,"edits":[{"find":"take 3","replace":"take 4"}]}`, id))
		},
		"named version": func(t *testing.T, id string) {
			_, err := f.quick.CreateNamedVersion(ctx, id, "Milestone")
			require.NoError(t, err)
		},
		"live sitting": func(t *testing.T, id string) {
			require.NoError(t, live(f.quick.CommitCollab(ctx, id, "", "typed live")))
			require.NoError(t, f.quick.CommitSitting(ctx, id, []string{"alice"}))
		},
	}
	for name, save := range saves {
		for _, behind := range []int{1, 3} {
			t.Run(fmt.Sprintf("%s, %d behind", name, behind), func(t *testing.T) {
				id := f.newDoc(t)
				for i := range 3 {
					_, err := f.quick.Update(ctx, id, "Spec", fmt.Sprintf("take %d", i+1))
					require.NoError(t, err)
				}
				_, err := f.db.Exec(`UPDATE docs SET version = version - ? WHERE id = ?`, behind, id)
				require.NoError(t, err)
				save(t, id)
				got, err := f.quick.Get(ctx, id)
				require.NoError(t, err)
				assert.Equal(t, 6, got.Version, "the number after the newest version's")
				hist, err := f.quick.History(ctx, id)
				require.NoError(t, err)
				assert.Equal(t, 6, hist.Versions[0].Version)
			})
		}
	}
}

func TestDocUpdated_CarriesTheDocAsStored(t *testing.T) {
	f := newOverlapFixture(t)
	ctx, id := actor("alice"), f.newDoc(t)
	f.repo.countdown, f.repo.meanwhile = 1, func() { require.NoError(t, live(f.quick.CommitCollab(ctx, id, "", "typed live"))) }
	_, err := f.slow.Update(ctx, id, "Renamed", "first")
	require.NoError(t, err)

	var payload []byte
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, docs.TopicUpdated).Scan(&payload))
	var evt docs.UpdatedEvent
	require.NoError(t, json.Unmarshal(payload, &evt))
	assert.Equal(t, "Renamed", evt.Doc.Title)
	assert.Contains(t, evt.Doc.Body, "typed live")
	assert.Equal(t, 4, evt.Doc.Version)
}

// live is a live room's commit for a test that asks only whether the whole of it was taken.
func live(_ bool, err error) error { return err }
