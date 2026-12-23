package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestLiveFrames_ANewRoleAndAProjectsRepositories: each write tells the pages other people have open, once, and a save that
// changes nothing tells nobody.
func TestLiveFrames_ANewRoleAndAProjectsRepositories(t *testing.T) {
	t.Parallel()
	f := newArchiveFixture(t)
	ctx := as(uOwner)
	frames := func(topic string) (payloads []json.RawMessage) {
		entries, err := f.store.Outbox.Unpublished(t.Context(), 500)
		require.NoError(t, err)
		for _, e := range entries {
			if e.Topic == topic {
				payloads = append(payloads, e.Payload)
			}
			require.NoError(t, f.store.Outbox.MarkPublished(t.Context(), e.ID))
		}
		return payloads
	}
	frames("")

	role, err := f.svc.rolesSvc.Create(ctx, wsDefault, uOwner, "Reviewers", "", nil, nil, false)
	require.NoError(t, err)
	var made roles.RoleEvent
	got := frames(roles.TopicUpdated)
	require.Len(t, got, 1)
	require.NoError(t, json.Unmarshal(got[0], &made))
	assert.Equal(t, []string{role.ID, wsDefault}, []string{made.RoleID, made.WorkspaceID})
	assert.Empty(t, made.WelcomeStepsAdded)

	for _, step := range []struct {
		name string
		do   func() error
		want int
	}{
		{"attach", func() error {
			return f.svc.workspaceSvc.AddRepo(ctx, pGeneral, "acme", "shop", "other", workspace.RepoRoleApp)
		}, 1},
		{"attach again", func() error {
			return f.svc.workspaceSvc.AddRepo(ctx, pGeneral, "acme", "shop", "other", workspace.RepoRoleApp)
		}, 0},
		{"tests with the code", func() error {
			_, err := f.svc.workspaceSvc.SetTestsLocation(ctx, pGeneral, workspace.TestsLocationSame)
			return err
		}, 1},
		{"the same answer", func() error {
			_, err := f.svc.workspaceSvc.SetTestsLocation(ctx, pGeneral, workspace.TestsLocationSame)
			return err
		}, 0},
		{"remove", func() error { return f.svc.workspaceSvc.RemoveRepo(ctx, "acme", "shop") }, 1},
	} {
		require.NoError(t, step.do(), step.name)
		got := frames(workspace.TopicProjectUpdated)
		require.Len(t, got, step.want, step.name)
		for _, payload := range got {
			var e workspace.ProjectUpdatedEvent
			require.NoError(t, json.Unmarshal(payload, &e))
			assert.True(t, e.Repositories, step.name)
			assert.Equal(t, pGeneral, e.ProjectID, step.name)
		}
	}
}
