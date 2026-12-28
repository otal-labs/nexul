package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/workspace"
)

// Reading the file takes as long as the git host does, and the settings may be saved again meanwhile.
func TestStackSyncsRepo_SettingsSavedDuringAComparison_AnnounceOnlyWhatWasDone(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	at := time.UnixMilli(1_800_000_000_000).UTC()
	event := func(id string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: id, Topic: stacksync.TopicChanged, Payload: stacksync.ChangedEvent{ProjectID: "project-general", Action: id}}
	}
	require.NoError(t, s.Projects.AddRepo(ctx, "project-general", workspace.RepoRef{Owner: "acme", Name: "app", FullName: "acme/app"}))
	read := stacksync.Sync{ProjectID: "project-general", Owner: "acme", Repo: "app", Path: "stacks.yaml", Enabled: true, EnabledBy: "alice", UpdatedAt: at}
	require.NoError(t, s.StackSyncs.Put(ctx, read, event("saved")))
	require.NoError(t, s.StackSyncs.Compared(ctx, read, at, 2, "", event("compared")))
	assert.Equal(t, 1, outboxCount(t, s, "compared"))

	saved := read
	saved.Path, saved.UpdatedAt = "deploy/stacks.yaml", at.Add(time.Second)
	require.NoError(t, s.StackSyncs.Put(ctx, saved, event("saved-again")))
	require.NoError(t, s.StackSyncs.Compared(ctx, read, at, 0, "no such file", event("failed")))
	require.NoError(t, s.StackSyncs.Stop(ctx, read, "may no longer change stacks", event("stopped")))
	require.NoError(t, s.StackSyncs.Applied(ctx, read, at, 0, event("applied")))

	got, err := s.StackSyncs.Get(ctx, "project-general")
	require.NoError(t, err)
	assert.True(t, got.Enabled, "what was read before says nothing of the new settings")
	assert.Zero(t, outboxCount(t, s, "failed"))
	assert.Zero(t, outboxCount(t, s, "stopped"))
	assert.Equal(t, 1, outboxCount(t, s, "applied"), "the stacks did change")
}
