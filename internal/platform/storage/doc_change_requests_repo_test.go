package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// The open cap is counted inside the insert; an accept is refused once the doc moved past the version its edits were
// checked on, saving nothing; a decided request takes no second decision; deleting the doc deletes its requests.
func TestDocChangeRequests_CapFenceAndDecisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-runbooks", ProjectID: "project-general", Name: "Runbooks", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, s.Docs.Create(ctx, &docs.Doc{ID: "d-1", ProjectID: "project-general", FolderID: "f-runbooks", Title: "Runbook", Body: "v1", Version: 1, CreatedAt: now, UpdatedAt: now}))

	require.NoError(t, s.Docs.Create(ctx, &docs.Doc{ID: "d-2", ProjectID: "project-general", FolderID: "f-runbooks", Title: "Other", Body: "v1", Version: 1, CreatedAt: now, UpdatedAt: now}))
	proposeOn := func(docID, id, by string) error {
		return s.Docs.InsertChangeRequest(ctx, &docs.ChangeRequest{
			ID: id, DocID: docID, Edits: []textedit.Edit{{Find: "v1", Replace: "v2"}}, BaseVersion: 1, ProposedBy: by, ProposedVia: "mcp", ProposedAt: now,
		}, 2, 3)
	}
	propose := func(id string) error { return proposeOn("d-1", id, "u-alice") }
	require.NoError(t, propose("c-1"))
	require.NoError(t, propose("c-2"))
	require.ErrorIs(t, propose("c-3"), docs.ErrChangeCap)
	require.NoError(t, proposeOn("d-2", "c-4", "u-alice"))
	require.ErrorIs(t, proposeOn("d-2", "c-5", "u-alice"), docs.ErrProposerCap, "the proposer's open requests across the workspace are capped too")
	require.NoError(t, proposeOn("d-2", "c-6", "u-carol"))
	n, err := s.Docs.CountOpenChangeRequests(ctx, "d-1")
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	// Someone saved version 2 after the reviewer's check read version 1.
	require.NoError(t, s.Docs.Update(ctx, &docs.Doc{ID: "d-1", Title: "Runbook", Body: "v1 edited", UpdatedAt: now}, "u-bob", "", nil))
	stale := &docs.Doc{ID: "d-1", Title: "Runbook", Body: "v2", UpdatedAt: now, Accepting: &docs.ChangeAcceptance{RequestID: "c-1", AtVersion: 1, DecidedBy: "u-bob", DecidedAt: now}}
	require.ErrorIs(t, s.Docs.Update(ctx, stale, "u-bob", "", nil), apperrs.ErrConflict)
	got, err := s.Docs.GetByID(ctx, "d-1")
	require.NoError(t, err)
	assert.Equal(t, 2, got.Version, "the refused accept saved nothing")

	fresh := &docs.Doc{ID: "d-1", Title: "Runbook", Body: "v2 edited", UpdatedAt: now, Accepting: &docs.ChangeAcceptance{
		RequestID: "c-1", AtVersion: 2, DecidedBy: "u-bob", DecidedAt: now, ProposedBy: "u-alice", ProposedVia: "mcp",
	}}
	require.NoError(t, s.Docs.Update(ctx, fresh, "u-bob", "", nil))
	history, err := s.Docs.ListVersionSummaries(ctx, "d-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"u-alice", "u-bob"}, history[0].EditorIDs, "the proposer wrote the text; the person who accepted it is credited after")
	assert.Equal(t, "mcp", history[0].Via)
	c, err := s.Docs.GetChangeRequest(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, docs.ChangeAccepted, c.State)
	assert.Equal(t, 3, c.Version)
	assert.Equal(t, []textedit.Edit{{Find: "v1", Replace: "v2"}}, c.Edits)

	require.ErrorIs(t, s.Docs.DeclineChangeRequest(ctx, "c-1", "u-bob", now), apperrs.ErrConflict)
	require.NoError(t, s.Docs.DeclineChangeRequest(ctx, "c-2", "u-bob", now))
	open, err := s.Docs.ListOpenChangeRequests(ctx, "d-1")
	require.NoError(t, err)
	assert.Empty(t, open)

	require.NoError(t, s.Docs.Trash(ctx, "d-1", "u-bob", now))
	require.NoError(t, s.Docs.Delete(ctx, "d-1"))
	_, err = s.Docs.GetChangeRequest(ctx, "c-2")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestMigration0244_ExistingFoldersSaveAsBeforeAndTheOpenListReadsItsIndex upgrades a database with a folder on it: the
// folder requires no review, and a doc's open requests, read on every doc_get, walk the partial index.
func TestMigration0244_ExistingFoldersSaveAsBeforeAndTheOpenListReadsItsIndex(t *testing.T) {
	db := migrateBefore(t, "0244")
	_, err := db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO doc_folders (id, project_id, parent_id, name, is_default, created_at, updated_at) VALUES ('f-old', 'p-web', '', 'Old', 0, 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "0244 and every later migration apply on top, as an upgrade would")

	var review int
	require.NoError(t, db.QueryRow(`SELECT review_required FROM doc_folders WHERE id = 'f-old'`).Scan(&review))
	assert.Equal(t, 0, review)
	plan := queryPlan(t, db, fmt.Sprintf(`SELECT COUNT(*) FROM doc_change_requests WHERE doc_id = '%s' AND state = 'open'`, "d-1"))
	assert.Contains(t, plan, "idx_doc_change_requests_open", plan)
}
