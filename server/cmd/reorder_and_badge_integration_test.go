package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/workspace"
)

// Each list is saved in the order that was checked, spaces around an id included.
func TestReorder_IDsWithSpaces_SaveTheOrderAsked(t *testing.T) {
	parallel(t)
	f, _ := subFixture(t)
	w, ctx := f.svc.workspaceSvc, as(uOwner)
	for _, name := range []string{"Sprint 1", "Sprint 2"} {
		_, err := w.CreateCategory(ctx, pGeneral, name, "", nil)
		require.NoError(t, err)
	}
	for name, list := range map[string]struct {
		ids     func() ([]string, error)
		reorder func(context.Context, string, []string) error
		parent  string
	}{
		"projects": {func() ([]string, error) {
			ps, err := w.List(ctx, wsDefault)
			return idsOf(ps, func(p *workspace.Project) string { return p.ID }), err
		}, w.Reorder, wsDefault},
		"categories": {func() ([]string, error) {
			cs, err := w.ListCategoriesByProject(ctx, pGeneral)
			return idsOf(cs, func(c *workspace.Category) string { return c.ID }), err
		}, w.ReorderCategories, pGeneral},
		"ticket types": {func() ([]string, error) {
			ts, err := w.ListTicketTypesByProject(ctx, pGeneral)
			return idsOf(ts, func(t *workspace.TicketType) string { return t.ID }), err
		}, w.ReorderTicketTypes, pGeneral},
	} {
		t.Run(name, func(t *testing.T) { //nolint:paralleltest // shares the fixture
			want, err := list.ids()
			require.NoError(t, err)
			require.Greater(t, len(want), 1)
			slices.Reverse(want)
			asked := slices.Clone(want)
			asked[0] = " " + asked[0] + " "

			require.NoError(t, list.reorder(ctx, list.parent, asked))
			got, err := list.ids()
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

// The badge counts the notices the inbox shows: none from a workspace the person left or about a project hidden from them.
func TestInbox_TheBadgeCountsWhatThePageShows(t *testing.T) {
	parallel(t)
	f, vault := subFixture(t)
	ctx := t.Context()
	var rows []*workspace.Notification
	for id, about := range map[string][3]string{
		"open": {wsDefault, string(workspace.SubjectInterview), pGeneral}, "hidden project": {wsDefault, string(workspace.SubjectInterview), vault},
		"left workspace": {"ws-left", string(workspace.SubjectMeeting), "m-1"}, "no workspace": {"", string(workspace.SubjectSecretsManager), "env:"},
	} {
		rows = append(rows, &workspace.Notification{ID: id, UserID: uReader, WorkspaceID: about[0], Kind: workspace.Kind("kind " + id),
			SubjectType: workspace.SubjectType(about[1]), SubjectID: about[2], SubjectTitle: id, CreatedAt: time.Now()})
	}
	require.NoError(t, f.store.Notifications.CreateMany(ctx, rows))

	shown, total, err := f.svc.notifSvc.Page(ctx, uReader, workspace.InboxFilter{UnreadOnly: true}, paging.Window{Limit: 50})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"open", "no workspace"}, idsOf(shown, func(n *workspace.Notification) string { return n.ID }))
	badge, err := f.svc.notifSvc.UnreadByWorkspace(ctx, uReader, "")
	require.NoError(t, err)
	assert.Equal(t, map[string]int{wsDefault: 1, "": 1}, badge)
	assert.Equal(t, 2, total)
}
