package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestDocsRepo_MirrorDocs_LeavesTrashedAndArchivedOut(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"doc-live", "doc-trashed", "doc-archived"} {
		require.NoError(t, s.Docs.Create(ctx, newTestDoc(id)))
	}
	require.NoError(t, s.Docs.Trash(ctx, "doc-trashed", "alice", time.Now()))
	require.NoError(t, s.Docs.SetArchived(ctx, "doc-archived", true))

	got, err := s.Docs.MirrorDocs(ctx, "project-general")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "doc-live", got[0].ID)
	assert.Equal(t, "SQLite, migrations, FTS5", got[0].Body, "the mirror reads bodies, which a project list leaves out")
}

func TestDocsRepo_Mirror_ASettingChangeAsksForAPushAndDeleteRemovesIt(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	_, err := s.Docs.GetMirror(ctx, "project-general")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	m := &docs.Mirror{ProjectID: "project-general", Repository: "acme/app", Path: "docs", Enabled: true, UpdatedBy: "alice", UpdatedAt: time.Now()}
	require.NoError(t, s.Docs.SaveMirror(ctx, m))
	saved, err := s.Docs.GetMirror(ctx, "project-general")
	require.NoError(t, err)
	at := time.Unix(1_800_000_000, 0).UTC()
	failed := eventbus.OutboxEvent{ID: "e-1", Topic: docs.TopicMirrorPushFailed, Payload: docs.MirrorPushFailedEvent{ProjectID: "project-general", UpdatedBy: "alice"}}
	require.NoError(t, s.Docs.RecordMirrorTry(ctx, &docs.Mirror{ProjectID: "project-general", TriedHash: "h0", Error: "remote hung up"}, saved.TriedHash, failed))
	assert.Len(t, outboxPayload(t, s, docs.TopicMirrorPushFailed), 1, "the failure's notice is written with it")
	require.NoError(t, s.Docs.RecordMirrorTry(ctx, &docs.Mirror{ProjectID: "project-general", TriedHash: "h1", PushedAt: &at, PushedDocs: 3, PushedSHA: "c0ffee"}, "h0"))
	enabled, err := s.Docs.EnabledMirrors(ctx)
	require.NoError(t, err)
	require.Len(t, enabled, 1)
	assert.Equal(t, "h1", enabled[0].TriedHash)
	assert.Equal(t, at, *enabled[0].PushedAt)

	require.NoError(t, s.Docs.RequestMirrorPush(ctx, "project-general"))
	refused := *enabled[0]
	refused.Error = "protected branch"
	require.NoError(t, s.Docs.RecordMirrorTry(ctx, &refused, "h1"))
	asked, err := s.Docs.GetMirror(ctx, "project-general")
	require.NoError(t, err)
	assert.Equal(t, "protected branch", asked.Error)
	assert.NotEqual(t, "h1", asked.TriedHash, "a push asked for while one was refused is still made")

	m.Path = "docs/specs"
	require.NoError(t, s.Docs.SaveMirror(ctx, m))
	got, err := s.Docs.GetMirror(ctx, "project-general")
	require.NoError(t, err)
	assert.NotEqual(t, asked.TriedHash, got.TriedHash, "a new folder pushes on the next pass")
	assert.Equal(t, 3, got.PushedDocs, "the last push is still reported")
	assert.Equal(t, "c0ffee", got.PushedSHA, "and its commit is still the only one the next push replaces")

	require.NoError(t, s.Docs.DeleteMirror(ctx, "project-general"))
	_, err = s.Docs.GetMirror(ctx, "project-general")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestDocsRepo_Mirror_SavedWhileItsFirstPushRuns_IsStillPushed(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	m := &docs.Mirror{ProjectID: "project-general", Repository: "acme/app", Path: "docs", Enabled: true, UpdatedBy: "alice", UpdatedAt: time.Now()}
	require.NoError(t, s.Docs.SaveMirror(ctx, m))
	pushing, err := s.Docs.GetMirror(ctx, "project-general")
	require.NoError(t, err)

	m.Path = "docs/specs"
	require.NoError(t, s.Docs.SaveMirror(ctx, m))
	require.NoError(t, s.Docs.RecordMirrorTry(ctx, &docs.Mirror{ProjectID: "project-general", TriedHash: "h1"}, pushing.TriedHash))

	got, err := s.Docs.GetMirror(ctx, "project-general")
	require.NoError(t, err)
	assert.NotEqual(t, "h1", got.TriedHash)
}
