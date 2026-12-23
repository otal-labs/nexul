package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TestChangesAtOnce_ToOneRecord_BothStay: two calls that each change another field of one role, play, workspace or booking page answer
// as saved, so both must be there. The one that lost would bring back what somebody just took away: a permission of a role,
// or a play that was switched off.
func TestChangesAtOnce_ToOneRecord_BothStay(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	ownerID, owner := signedInOwner(t, store, svc)
	call := func(tool, args string) string {
		text, failed := toolText(t, h, owner, tool, args)
		assert.False(t, failed, text)
		return text
	}
	created := func(tool, args string) string {
		var out struct{ ID string }
		require.NoError(t, json.Unmarshal([]byte(call(tool, args)), &out))
		return out.ID
	}
	const ws = `"workspace_id":"workspace-default"`
	role := created("role_update", `{`+ws+`,"name":"Racers","permissions":["docs:read"]}`)
	play := created("play_create", `{`+ws+`,"label":"Race","type":"ticket","description":"d","instructions":"i","show_when_stage":"backlog"}`)
	for i := range 4 {
		on := i%2 == 0
		perms, length := `["docs:read"]`, 30
		if on {
			perms, length = `["docs:read","tickets:read"]`, 45
		}
		var wg sync.WaitGroup
		for _, c := range [][2]string{
			{"role_update", fmt.Sprintf(`{%s,"id":%q,"permissions":%s}`, ws, role, perms)},
			{"role_update", fmt.Sprintf(`{%s,"id":%q,"name":"Racers %d"}`, ws, role, i)},
			{"play_update", fmt.Sprintf(`{%s,"id":%q,"enabled":%t}`, ws, play, on)},
			{"play_update", fmt.Sprintf(`{%s,"id":%q,"instructions":"text %d"}`, ws, play, i)},
			{"workspace_update", fmt.Sprintf(`{"id":"workspace-default","name":"Acme %d"}`, i)},
			{"workspace_update", fmt.Sprintf(`{"id":"workspace-default","slug":"acme-%d"}`, i)},
			{"booking_page_update", fmt.Sprintf(`{%s,"duration_minutes":%d}`, ws, length)},
			{"booking_page_update", fmt.Sprintf(`{%s,"notice_minutes":%d}`, ws, 60*(i+1))},
		} {
			wg.Go(func() { call(c[0], c[1]) })
		}
		wg.Wait()

		r, err := store.Roles.Get(t.Context(), role)
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("Racers %d", i), r.Name)
		assert.Equal(t, on, slices.Contains(r.Permissions, permissions.TicketsRead), "round %d: the permission as the last call left it", i)
		p, err := store.Plays.Get(t.Context(), play)
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("text %d", i), p.Instructions)
		assert.Equal(t, on, p.Enabled, "round %d: the switch as the last call left it", i)
		w, err := store.Workspaces.Get(t.Context(), "workspace-default")
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("Acme %d acme-%d", i, i), w.Name+" "+w.Slug)
		page, err := store.Meetings.BookingPage(t.Context(), ownerID)
		require.NoError(t, err)
		assert.Equal(t, []int{length, 60 * (i + 1)}, []int{page.DurationMinutes, page.NoticeMinutes}, "round %d", i)
	}
}
