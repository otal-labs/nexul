package storage

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLastHealthyDeploy_ReadsTheStacksIndex runs the query as sqlc ships it: every ticket_get and test result reads
// it, so it must seek the stack's deploys instead of walking every healthy deploy on the instance.
func TestLastHealthyDeploy_ReadsTheStacksIndex(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	file, err := os.ReadFile("queries/deploys.sql")
	require.NoError(t, err)
	_, block, ok := strings.Cut(string(file), "-- name: LastHealthyDeploy :one\n")
	require.True(t, ok)
	var lines []string
	for _, line := range strings.Split(block, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			lines = append(lines, line)
		}
	}
	query, _, _ := strings.Cut(strings.Join(lines, "\n"), ";")

	plan := queryPlan(t, s.db, query, "st-1")

	assert.Contains(t, plan, "idx_deploys_stack_created", plan)
}
