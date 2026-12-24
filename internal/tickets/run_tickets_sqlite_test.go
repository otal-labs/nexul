package tickets_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestRunTickets_ANarrowedRunFilesUpToItsCapAndNobodyElseIsHeld: parallel creates one below the cap land exactly one,
// deleting makes no room, and a person, a run with every tool and another narrowed run still file.
func TestRunTickets_ANarrowedRunFilesUpToItsCapAndNobodyElseIsHeld(t *testing.T) {
	t.Parallel()
	m := newMerges(t)
	run := func(trail string, toolset mcptool.Toolset) context.Context {
		return identity.WithActor(context.Background(), identity.Actor{ID: "alice", MCP: true, Run: true, Trail: trail, Toolset: string(toolset)})
	}
	for trail, target := range map[string]string{"held": "ticket", "other": "doc"} {
		m.exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at)
VALUES (?, 'workspace-default', 'p', 'Split with AI', ?, ?, 'project-general', 'alice', 'mcp', 'running', 1)`, trail, target, m.keep.ID)
	}
	held := run("held", mcptool.ToolsetTicketsDocs)
	file := func(ctx context.Context, title string) (*tickets.Ticket, error) {
		return m.svc.Create(ctx, "project-general", title, "", "", "", tickets.CreateOptions{ViaMCP: true})
	}
	first, err := file(held, "Piece 1")
	require.NoError(t, err)
	for i := 2; i < tickets.MaxRunTickets; i++ {
		_, err := file(held, fmt.Sprintf("Piece %d", i))
		require.NoError(t, err)
	}

	var landed atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			_, err := file(held, fmt.Sprintf("Racer %d", i))
			if err == nil {
				landed.Add(1)
				return
			}
			assert.ErrorIs(t, err, tickets.ErrRunTickets)
			assert.ErrorIs(t, err, apperrs.ErrConflict)
		})
	}
	wg.Wait()
	assert.Equal(t, int32(1), landed.Load())

	require.NoError(t, m.svc.Delete(person(), first.ID))
	_, err = file(held, "In its place")
	require.ErrorIs(t, err, tickets.ErrRunTickets, "deleting a ticket makes no room")

	for name, ctx := range map[string]context.Context{
		"a person": person(), "the same run with every tool": run("held", ""), "another narrowed run": run("other", mcptool.ToolsetTicketsDocs),
	} {
		_, err := file(ctx, "By "+name)
		assert.NoError(t, err, name)
	}
}
