package storage

import (
	"context"
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// A page round-trips with its listed stacks in order; its stretches read every open one and those that ended inside
// the window, from all three sources; a summary moves the page's version and an empty one removes it; an off page has no
// address.
func TestStatusPages_RoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newTestDB(t)
	s := New(db, testEncKey)
	r := s.StatusPages
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"s-api", "s-web"} {
		require.NoError(t, s.Stacks.Create(ctx, &deploy.Stack{ID: id, ProjectID: "project-general", Name: id, Slug: id, Machine: "m-1", Strategy: deploy.StrategyCompose}))
	}
	_, err := r.StatusPage(ctx, "project-general")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	page := &deploy.StatusPage{ProjectID: "project-general", Site: "site-a", Title: "Acme", UpdatedBy: "u-alice", UpdatedAt: now,
		Stacks: []deploy.StatusPageStack{{StackID: "s-web", Name: "Web"}, {StackID: "s-api", Name: "API"}}}
	require.NoError(t, r.SaveStatusPage(ctx, page))
	got, err := r.StatusPage(ctx, "project-general")
	require.NoError(t, err)
	assert.Equal(t, page.Stacks, got.Stacks)
	bySite, err := r.StatusPageBySite(ctx, "site-a")
	require.NoError(t, err)
	assert.Equal(t, 1, bySite.Version)

	old, recent := now.Add(-60*24*time.Hour).Unix(), now.Add(-time.Hour).Unix()
	for _, q := range []string{
		`INSERT INTO service_outages (id, stack_id, service, container, started_at, ended_at) VALUES ('o-old', 's-api', 'web', 'c', ?1, ?1 + 60)`,
		`INSERT INTO service_outages (id, stack_id, service, container, started_at, ended_at) VALUES ('o-long', 's-api', 'db', 'c', ?, ?2)`,
		`INSERT INTO service_outages (id, stack_id, service, container, started_at) VALUES ('o-open', 's-api', 'web', 'c', ?)`,
		`INSERT INTO error_rate_episodes (id, stack_id, started_at, peak_percent, requests, errors, limit_percent, window_minutes, min_requests, ended_at) VALUES ('e-new', 's-web', ?2, 9, 100, 9, 5, 5, 20, ?2)`,
		`INSERT INTO degraded_episodes (id, stack_id, service, container, started_at, ended_at) VALUES ('h-new', 's-web', 'web', 'c', ?2, ?2), ('h-old', 's-web', 'web', 'c', ?1, ?1)`,
		`INSERT INTO degraded_episodes (id, stack_id, service, container, started_at) VALUES ('h-open', 's-web', 'web', 'c', ?)`,
		`INSERT INTO stack_check_episodes (id, check_id, stack_id, started_at, ended_at) VALUES ('c-new', 'k-1', 's-web', ?2, ?2)`,
	} {
		_, err := db.ExecContext(ctx, q, old, recent)
		require.NoError(t, err)
	}
	stretches, err := r.StatusStretches(ctx, "project-general", now.Add(-30*24*time.Hour), 10)
	require.NoError(t, err)
	ids := []string{}
	for _, st := range stretches {
		ids = append(ids, st.ID)
	}
	assert.Equal(t, []string{"h-open", "o-open", "c-new", "e-new", "h-new", "o-long"}, ids,
		"the open ones first however old; one that began before the window and ended inside it is in; one over before it is out")

	require.NoError(t, r.SaveIncidentSummary(ctx, "project-general", "c-new", "Fixed", "u-alice", now))
	sums, err := r.IncidentSummaries(ctx, "project-general", []string{"c-new", "e-new"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"c-new": "Fixed"}, sums)
	require.NoError(t, r.SaveIncidentSummary(ctx, "project-general", "c-new", "", "u-alice", now))
	sums, err = r.IncidentSummaries(ctx, "project-general", []string{"c-new"})
	require.NoError(t, err)
	assert.Empty(t, sums)
	bySite, err = r.StatusPageBySite(ctx, "site-a")
	require.NoError(t, err)
	assert.Equal(t, 3, bySite.Version)
	require.ErrorIs(t, r.SaveIncidentSummary(ctx, "project-none", "c-new", "x", "u-alice", now), apperrs.ErrNotFound)

	page.Site = ""
	require.NoError(t, r.SaveStatusPage(ctx, page))
	_, err = r.StatusPageBySite(ctx, "site-a")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestStatusStretches_ReadEverySourceThroughAnIndex guards the page's one read: every source is searched by stack
// through an index, never scanned, so a stranger's read stays bounded by the listed stacks however long their history.
func TestStatusStretches_ReadEverySourceThroughAnIndex(t *testing.T) {
	raw, err := os.ReadFile("queries/status_pages.sql")
	require.NoError(t, err)
	query := strings.SplitN(strings.SplitN(string(raw), "-- name: ListStatusStretches :many", 2)[1], "-- name: ", 2)[0]
	query = regexp.MustCompile(`sqlc\.arg\((\w+)\)`).ReplaceAllString(query, ":$1")
	plan := queryPlan(t, newTestDB(t), query, sql.Named("project_id", "p"), sql.Named("since", 0), sql.Named("max_rows", 200))
	for _, step := range strings.Split(plan, "; ") {
		assert.NotRegexp(t, `^SCAN [a-z]\b`, step, plan)
	}
	assert.Contains(t, plan, "idx_service_outages_stack_ended", "outages are searched by stack and end, open or ended since")
}
