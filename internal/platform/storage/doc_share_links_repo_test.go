package storage

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A link opens its doc by the secret's hash only while it is unexpired, the doc neither archived nor trashed and its
// workspace not archived; the list holds only live links; the day stamp sticks; a revoke reports whether it found one.
func TestDocShareLinks_RoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newTestStore(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	require.NoError(t, s.Docs.CreateFolder(ctx, &docs.Folder{ID: "f-specs", ProjectID: "project-general", Name: "Specs", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, s.Docs.Create(ctx, &docs.Doc{ID: "d-spec", ProjectID: "project-general", FolderID: "f-specs", Title: "Acme spec", Body: "x", Version: 2, CreatedAt: now, UpdatedAt: now}))
	hash := func(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }
	live := &docs.ShareLink{ID: "l-live", DocID: "d-spec", CreatedBy: "u-alice", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	old := &docs.ShareLink{ID: "l-old", DocID: "d-spec", CreatedBy: "u-alice", CreatedAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour)}
	require.NoError(t, s.Docs.CreateShareLink(ctx, live, hash("live")))
	require.NoError(t, s.Docs.CreateShareLink(ctx, old, hash("old")))

	listed, err := s.Docs.ShareLinks(ctx, "d-spec", now, 20)
	require.NoError(t, err)
	assert.Equal(t, []*docs.ShareLink{live}, listed, "an expired link is not live")

	sd, err := s.Docs.SharedDoc(ctx, hash("live"), now)
	require.NoError(t, err)
	assert.Equal(t, "l-live", sd.LinkID)
	assert.Equal(t, &docs.Doc{ID: "d-spec", Title: "Acme spec", FolderID: "f-specs", Version: 2, UpdatedAt: now}, sd.Doc)
	for name, token := range map[string]string{"expired": "old", "unknown": "nobody"} {
		_, err = s.Docs.SharedDoc(ctx, hash(token), now)
		require.ErrorIs(t, err, apperrs.ErrNotFound, name)
	}
	require.NoError(t, s.Docs.TouchShareLink(ctx, "l-live", "2026-12-10"))
	sd, err = s.Docs.SharedDoc(ctx, hash("live"), now)
	require.NoError(t, err)
	assert.Equal(t, "2026-12-10", sd.LastUsedOn)

	require.NoError(t, s.Docs.SetArchived(ctx, "d-spec", true))
	_, err = s.Docs.SharedDoc(ctx, hash("live"), now)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an archived doc")
	require.NoError(t, s.Docs.SetArchived(ctx, "d-spec", false))
	at := now
	require.NoError(t, s.Workspaces.SetArchived(ctx, "workspace-default", &at, now))
	_, err = s.Docs.SharedDoc(ctx, hash("live"), now)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an archived workspace")
	require.NoError(t, s.Workspaces.SetArchived(ctx, "workspace-default", nil, now))
	require.NoError(t, s.Docs.Trash(ctx, "d-spec", "u-alice", now))
	_, err = s.Docs.SharedDoc(ctx, hash("live"), now)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a trashed doc")

	found, err := s.Docs.DeleteShareLink(ctx, "d-other", "l-live")
	require.NoError(t, err)
	assert.False(t, found, "a link is revoked through its own doc only")
	found, err = s.Docs.DeleteShareLink(ctx, "d-spec", "l-live")
	require.NoError(t, err)
	assert.True(t, found)
}
