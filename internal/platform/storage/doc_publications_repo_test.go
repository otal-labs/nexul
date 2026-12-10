package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A publication round-trips by folder and by site; a second save changes only indexing; a site's pages leave out its
// archived and trashed docs and every other folder's; an archived workspace's site reads as gone; a delete takes it down.
func TestDocPublications_RoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"f-site", "f-other"} {
		require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: id, ProjectID: "project-general", Name: id, CreatedAt: now, UpdatedAt: now}))
	}
	for id, folder := range map[string]string{"d-live": "f-site", "d-archived": "f-site", "d-trashed": "f-site", "d-other": "f-other"} {
		require.NoError(t, s.Docs.Create(ctx, &docs.Doc{ID: id, ProjectID: "project-general", FolderID: folder, Title: id, Body: "body of " + id, Version: 1, CreatedAt: now, UpdatedAt: now}))
	}
	require.NoError(t, s.Docs.SetArchived(ctx, "d-archived", true))
	require.NoError(t, s.Docs.Trash(ctx, "d-trashed", "u-alice", now))

	require.NoError(t, s.Docs.SavePublication(ctx, &docs.Publication{FolderID: "f-site", Site: "site-a", PublishedBy: "u-alice", PublishedAt: now}))
	require.NoError(t, s.Docs.SavePublication(ctx, &docs.Publication{FolderID: "f-site", Site: "site-b", Indexable: true, PublishedBy: "u-bob", PublishedAt: now}))
	p, err := s.Docs.PublicationBySite(ctx, "site-a")
	require.NoError(t, err)
	assert.Equal(t, &docs.Publication{FolderID: "f-site", FolderName: "f-site", Site: "site-a", Indexable: true, PublishedBy: "u-alice", PublishedAt: now}, p,
		"a second save changes only indexing")
	pubs, err := s.Docs.Publications(ctx, "project-general")
	require.NoError(t, err)
	assert.Len(t, pubs, 1)

	pages, err := s.Docs.PublishedDocs(ctx, "f-site", 500)
	require.NoError(t, err)
	require.Len(t, pages, 1)
	assert.Equal(t, "d-live", pages[0].ID)
	bodies, err := s.Docs.PublishedBodies(ctx, "f-site", []string{"d-live", "d-archived", "d-trashed", "d-other"})
	require.NoError(t, err)
	require.Len(t, bodies, 1)
	assert.Equal(t, "body of d-live", bodies[0].Body)

	at := now
	require.NoError(t, s.Workspaces.SetArchived(ctx, "workspace-default", &at, now))
	_, err = s.Docs.PublicationBySite(ctx, "site-a")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an archived workspace's site is gone")
	require.NoError(t, s.Workspaces.SetArchived(ctx, "workspace-default", nil, now))

	require.NoError(t, s.Docs.DeletePublication(ctx, "f-site"))
	_, err = s.Docs.PublicationBySite(ctx, "site-a")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}
