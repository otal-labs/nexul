package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestGoalRuns_ReadCostsTheSameForAnyNumberOfPieces: the goal's runs are one read however many pieces it is split into,
// and only someone who reads its project gets them.
func TestGoalRuns_ReadCostsTheSameForAnyNumberOfPieces(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	runner := plays.NewRunner(plays.RunnerConfig{
		Plays: f.store.Plays, Trails: f.store.PlayTrails, Queue: f.store.PlayQueue, Goals: f.store.Goals, Facts: playsFacts{store: f.store}, Perm: f.svc.accessSvc,
		Projects: playsProjectLookup{memoriesProjectLookup{projects: f.store.Projects}},
		Targets:  playsTargetReader{tickets: f.svc.ticketsSvc, docs: f.svc.docsSvc, workspace: f.svc.workspaceSvc, deploy: f.svc.deploySvc},
	})
	var play string
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT id FROM plays WHERE builtin_key = 'fix-with-ai' AND workspace_id = 'workspace-default'`).Scan(&play))
	split := func(from, to int) {
		for i := from; i < to; i++ {
			id := fmt.Sprintf("piece-%d", i)
			_, err := db.ExecContext(t.Context(), `INSERT INTO tickets (id, title, body, status, project_id, position, created_at, updated_at) VALUES (?, ?, '', 'open', 'project-general', (SELECT COUNT(*) FROM tickets), 1, 1)`, id, id)
			require.NoError(t, err)
			_, err = db.ExecContext(t.Context(), `INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES (?, 'parent', ?, 1)`, id, f.ticket.ID)
			require.NoError(t, err)
		}
	}
	split(0, 2)
	_, err := runner.ApproveGoal(identitytest.OwnDevice(signedIn(uOwner)), f.ticket.ID, plays.GoalApprovalInput{PlayID: play, Mine: true})
	require.NoError(t, err)

	cost := func(pieces int) int64 {
		st.Reset()
		got, err := runner.GoalRuns(signedIn(uOwner), f.ticket.ID)
		require.NoError(t, err)
		require.Len(t, got.Pieces, pieces)
		return int64(st.Count())
	}
	few := cost(2)
	split(2, 15)
	assert.Equal(t, few, cost(15))

	_, err = runner.GoalRuns(signedIn(uOutsider), f.ticket.ID)
	assert.Equal(t, notFound, outcome(err))
	_, err = runner.ApproveGoal(identitytest.OwnDevice(signedIn(uReader)), f.ticket.ID, plays.GoalApprovalInput{PlayID: play})
	assert.Equal(t, forbidden, outcome(err), "approving takes tickets:write")
}
