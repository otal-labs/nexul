package storage

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0361_WhoseASessionIsReadsNoOtherRunOnTheComputer: the list of live sessions asks this on every refresh.
func TestMigration0361_WhoseASessionIsReadsNoOtherRunOnTheComputer(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	queries, err := os.ReadFile("queries/pairing.sql")
	require.NoError(t, err)
	_, query, ok := strings.Cut(string(queries), "-- name: ListPairingOwnSessions :many\n")
	require.True(t, ok)
	query, _, _ = strings.Cut(query, ";")
	query = strings.NewReplacer("sqlc.slice('session_ids')", "'a', 'b'", "sqlc.arg(computer_id)", "'c'", "sqlc.arg(starter_id)", "'u'").Replace(query)
	plan := queryPlan(t, s.db, query)
	assert.Contains(t, plan, "SEARCH play_trails USING INDEX idx_play_trails_session (harness_session_id=?)")
}
