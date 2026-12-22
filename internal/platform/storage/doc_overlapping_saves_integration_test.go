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

// readThen runs meanwhile once a save has read the doc and before it writes: the instant someone else's save lands.
type readThen struct {
	docs.Repo
	meanwhile func()
}

func (r *readThen) GetByID(ctx context.Context, id string) (*docs.Doc, error) {
	d, err := r.Repo.GetByID(ctx, id)
	if run := r.meanwhile; run != nil {
		r.meanwhile = nil
		run()
	}
	return d, err
}

type overlapFixture struct {
	db *sql.DB
	// slow is the service whose saves repo interrupts; quick is anyone else's.
	repo        *readThen
	slow, quick *docs.Service
}

func newOverlapFixture(t *testing.T) overlapFixture {
	t.Helper()
	db := newDB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	accessSvc := access.NewService(s.Access, realUsers{s.Users})
	seedUser(t, s, "alice", "alice")
	joinDefaultWorkspace(t, s, accessSvc, "alice")
	repo := &readThen{Repo: s.Docs}
	return overlapFixture{db: db, repo: repo, slow: docs.NewService(repo, accessSvc, nil), quick: docs.NewService(s.Docs, accessSvc, nil)}
}

func (f overlapFixture) newDoc(t *testing.T) string {
	t.Helper()
	doc, err := f.quick.Create(actor("alice"), "project-general", "Spec", "first")
	require.NoError(t, err)
	return doc.ID
}

func TestDocSaves_OneLandingInsideAnother_KeepBoth(t *testing.T) {
	ctx := actor("alice")
	saves := map[string]struct {
		run         func(t *testing.T, s *docs.Service, id string)
		title, body string
	}{
		"live commit": {body: "typed live", run: func(t *testing.T, s *docs.Service, id string) {
			require.NoError(t, s.CommitCollab(ctx, id, "", "typed live"))
		}},
		"live commit with a title": {title: "Retitled", body: "typed under it", run: func(t *testing.T, s *docs.Service, id string) {
			require.NoError(t, s.CommitCollab(ctx, id, "Retitled", "typed under it"))
		}},
		"rename": {title: "Renamed", run: func(t *testing.T, s *docs.Service, id string) {
			_, err := s.Update(ctx, id, "Renamed", "first")
			require.NoError(t, err)
		}},
		"doc_update title": {title: "Renamed by tool", run: func(t *testing.T, s *docs.Service, id string) {
			callDocTool(t, s, "doc_update", fmt.Sprintf(`{"id":%q,"title":"Renamed by tool"}`, id))
		}},
		"doc_update body": {body: "written by tool", run: func(t *testing.T, s *docs.Service, id string) {
			callDocTool(t, s, "doc_update", fmt.Sprintf(`{"id":%q,"body":"written by tool"}`, id))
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
				id := f.newDoc(t)
				f.repo.meanwhile = func() { quick.run(t, f.quick, id) }
				slow.run(t, f.slow, id)
				require.Nil(t, f.repo.meanwhile, "the second save read nothing, so nothing landed inside it")

				got, err := f.quick.Get(ctx, id)
				require.NoError(t, err)
				assert.Equal(t, cmp.Or(slow.title, quick.title, "Spec"), got.Title)
				assert.Contains(t, got.Body, cmp.Or(slow.body, quick.body, "first"))
				assert.Equal(t, 3, got.Version, "each save takes a number of its own")
				broken, err := storage.CheckInvariants(t.Context(), f.db, true)
				require.NoError(t, err)
				assert.Empty(t, broken)
				require.NoError(t, f.quick.CommitSitting(ctx, id, []string{"alice"}), "the sitting's version is lost")
				_, err = f.quick.Update(ctx, id, "Next", "next save")
				require.NoError(t, err)
			})
		}
	}
}

func TestDocUpdated_CarriesTheDocAsStored(t *testing.T) {
	f := newOverlapFixture(t)
	ctx, id := actor("alice"), f.newDoc(t)
	f.repo.meanwhile = func() { require.NoError(t, f.quick.CommitCollab(ctx, id, "", "typed live")) }
	_, err := f.slow.Update(ctx, id, "Renamed", "first")
	require.NoError(t, err)

	var payload []byte
	require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, docs.TopicUpdated).Scan(&payload))
	var evt docs.UpdatedEvent
	require.NoError(t, json.Unmarshal(payload, &evt))
	assert.Equal(t, "Renamed", evt.Doc.Title)
	assert.Contains(t, evt.Doc.Body, "typed live")
	assert.Equal(t, 3, evt.Doc.Version)
}
