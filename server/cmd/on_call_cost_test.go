package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
)

// TestOnCallShifts_CostTheSameForAnyNumberOfRotationsAndWeeks: a calendar's on-call weeks take the same statements for one
// project and one week as for a dozen projects and two months, and name whom each project's own page does.
func TestOnCallShifts_CostTheSameForAnyNumberOfRotationsAndWeeks(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	exec := func(q string, args ...any) {
		_, err := db.ExecContext(t.Context(), q, args...)
		require.NoError(t, err)
	}
	// The owner and the writer hold the role; the writer may open neither the stacks nor any project but the first.
	exec(`INSERT INTO roles (id, workspace_id, name, permissions, created_at, updated_at) VALUES ('role-ops', 'workspace-default', 'Ops', '[]', 1, 1)`)
	for _, user := range []string{uOwner, uWriter} {
		exec(`INSERT INTO member_roles (workspace_id, user_id, role_id, created_at) VALUES ('workspace-default', ?, 'role-ops', 1)`, user)
	}
	rotate := func(project string) {
		exec(`INSERT INTO on_call_rotations (project_id, role_id, set_by, since) VALUES (?, 'role-ops', ?, 1)`, project, uOwner)
	}
	rotate(pGeneral)
	now := time.Now().UTC()
	cost := func(weeks int) (int64, []deploy.OnCallShift) {
		st.Reset()
		got, err := f.svc.deploySvc.OnCallShifts(signedIn(uOwner), wsDefault, now, now.AddDate(0, 0, 7*weeks))
		require.NoError(t, err)
		return st.Count(), got
	}
	one, shifts := cost(1)
	require.NotEmpty(t, shifts)
	for i := range 11 {
		id := fmt.Sprintf("p-more-%d", i)
		exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES (?, ?, ?, ?, 'workspace-default', 1, 1)`, id, id, fmt.Sprintf("M%c", 'A'+i), 10+i)
		rotate(id)
	}
	many, shifts := cost(8)
	assert.Equal(t, one, many)
	assert.GreaterOrEqual(t, len(shifts), 12*8)

	for _, s := range shifts {
		if s.StartsAt.After(now) {
			continue
		}
		page, err := f.svc.deploySvc.OnCall(signedIn(uOwner), s.ProjectID)
		require.NoError(t, err)
		assert.Equal(t, page.OnNow, s.Login, s.ProjectID)
	}
	hidden, err := f.svc.deploySvc.OnCallShifts(signedIn(uOutsider), wsDefault, now, now.AddDate(0, 0, 7))
	require.NoError(t, err)
	assert.Empty(t, hidden)
}
