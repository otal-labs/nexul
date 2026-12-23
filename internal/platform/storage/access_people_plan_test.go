package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPeopleInAProject_StartsFromThePersonsOwnRules: started from the projects, the team page read every project's rules
// for every person, half a second at 400 people and 200 projects.
func TestPeopleInAProject_StartsFromThePersonsOwnRules(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	_, err := s.Access.PeopleInAProject(t.Context(), []string{"u-1"})
	require.NoError(t, err)
	query, args := st.Last()
	plan := queryPlan(t, s.db, query, args...)
	assert.Contains(t, plan, "SEARCH o USING INDEX idx_permission_overwrites_user (user_id=? AND resource_type=?)", plan)
	assert.Contains(t, plan, "SEARCH o USING INDEX idx_permission_overwrites_role (role_id=? AND resource_type=?)", plan)
	assert.NotContains(t, plan, "SCAN p", plan)
}
