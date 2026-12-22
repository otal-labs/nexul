package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
)

// TestStackSleepRepo_StrayRoutesToClose: a route to a container nobody knows is closed when it may be a closed copy's, and
// production's hostname is not closed for it.
func TestStackSleepRepo_StrayRoutesToClose(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx, now := t.Context(), time.Now().UTC()
	for _, st := range []deploy.Stack{
		{ID: "shop", Name: "Shop", Slug: "shop", Machine: "m1"},
		{ID: "copy", Name: "shop-x", Slug: "shop-x", Machine: "m1", DerivedFrom: "shop"},
		{ID: "blog", Name: "blog", Slug: "blog", Machine: "m2"},
	} {
		st.Strategy, st.CreatedAt, st.UpdatedAt = deploy.StrategyCompose, now, now
		require.NoError(t, s.Stacks.Create(ctx, &st))
		require.NoError(t, s.Services.Create(ctx, &deploy.Container{ID: "c-" + st.ID, StackID: st.ID, Name: "web", ContainerName: st.Slug + "-web-1"}))
	}
	routes := []deploy.GatewayRoute{
		{ID: "known", Container: "c-shop", Name: "shop-web-1"},
		{ID: "production, by its container's name", Container: "gone", Name: "shop-web-1"},
		{ID: "production, by the stack's name", Name: "Shop"},
		{ID: "the copy, by its container's name", Container: "gone", Name: "shop-x-web-1"},
		{ID: "the copy, by the stack's name", Name: "shop-x"},
		{ID: "a name nothing explains", Container: "gone", Name: "own-name"},
	}
	closed := func(machine string) []string {
		ids, err := s.StackSleep.StrayRoutesToClose(ctx, machine, routes)
		require.NoError(t, err)
		return ids
	}
	assert.Empty(t, closed("m1"), "with no closed copy there every route stays")
	for _, want := range [][]string{{"copy"}, nil} {
		changed, err := s.Stacks.SetRequireLogin(ctx, []string{"copy"}, true)
		require.NoError(t, err)
		assert.Equal(t, want, changed, "only what was open")
	}
	assert.Equal(t, []string{"the copy, by its container's name", "the copy, by the stack's name", "a name nothing explains"}, closed("m1"))
	assert.Equal(t, []string{"the copy, by its container's name", "the copy, by the stack's name"}, closed("m2"), "where it may have run before it moved")
	require.NoError(t, s.Stacks.Create(ctx, &deploy.Stack{ID: "thief", Name: "mine", Slug: "mine", Machine: "m1", Strategy: deploy.StrategyCompose, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, s.Services.Create(ctx, &deploy.Container{ID: "c-thief", StackID: "thief", Name: "web", ContainerName: "shop-x-web-1"}))
	ids, err := s.StackSleep.StrayRoutesToClose(ctx, "m1", []deploy.GatewayRoute{
		{ID: "through another stack's row", Container: "c-thief", Name: "Shop-X-web-1."}, {ID: "its own", Container: "c-copy", Name: "shop-x-web-1"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"through another stack's row"}, ids, "the copy's own row says so itself")
	for name, want := range map[string]bool{"shop-x": true, "shop-x-web-1": true, "Shop-X-Web-1.": true, "shop-web-1": false, "": false} {
		got, err := s.StackSleep.ClosedCopyNamed(ctx, name)
		require.NoError(t, err)
		assert.Equal(t, want, got, name)
	}
}
