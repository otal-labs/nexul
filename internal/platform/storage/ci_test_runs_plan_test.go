package storage

import (
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCITestRunsOf_LooksUpEachKey guards every ticket read of flakiness: each key is one primary-key lookup, never a
// search of every kept run of the project, which reverts if json_each stops being the outer loop.
func TestCITestRunsOf_LooksUpEachKey(t *testing.T) {
	src, err := os.ReadFile("queries/ci_reports.sql")
	require.NoError(t, err)
	m := regexp.MustCompile(`(?s)-- name: CITestRunsOf :many\n(.*?);`).FindSubmatch(src)
	require.NotNil(t, m)
	query := regexp.MustCompile(`sqlc\.arg\((\w+)\)`).ReplaceAllString(string(m[1]), ":$1")
	db := newTestDB(t)

	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, sql.Named("keys", `[["acme/app","main","unit","logs in"]]`), sql.Named("project_id", "p-1"))
	require.NoError(t, err)
	defer func() { _ = rows.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	joined := strings.Join(plan, "\n")
	assert.Regexp(t, `SEARCH r USING (INDEX sqlite_autoindex_ci_test_runs_1|PRIMARY KEY) \(project_id=\? AND repository=\? AND branch=\? AND suite=\? AND name=\?\)`, joined)
	assert.NotContains(t, joined, "SCAN r")
}
