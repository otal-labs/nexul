package storage

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
)

// NEXUL_INVARIANTS_DB names a database to report on: counts per invariant only, never row content.
func TestCheckInvariants_OnDatabase(t *testing.T) {
	path := os.Getenv("NEXUL_INVARIANTS_DB")
	if path == "" {
		t.Skip("NEXUL_INVARIANTS_DB is not set")
	}
	db, err := testutil.OpenReadOnly(path)
	require.NoError(t, err)
	defer func() { _ = db.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	ctx := context.Background()
	for _, inv := range Invariants() {
		start := time.Now()
		v, err := checkInvariant(ctx, db, inv)
		require.NoError(t, err, inv.Name)
		t.Logf("%-40s %6d rows  %v", inv.Name, v.Count, time.Since(start).Round(time.Millisecond))
	}
	start := time.Now()
	got, err := CheckInvariants(ctx, db, false)
	require.NoError(t, err)
	t.Logf("all %d invariants in %v, %d failing", len(Invariants())+2, time.Since(start).Round(time.Millisecond), len(got))
	for _, v := range got {
		t.Logf("FAIL %s %d", v.Name, v.Count)
	}
}

func TestCheckInvariants_FreshDatabasePasses(t *testing.T) {
	t.Parallel()
	got, err := CheckInvariants(context.Background(), newTestDB(t), true)
	require.NoError(t, err)
	require.Empty(t, got)
}

// A millisecond column holding a real time is not past year 9999; a seconds column holding one is.
func TestCheckInvariants_TimeUnitsPerColumn(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	now := time.Now()
	_, err := db.Exec(`INSERT INTO tickets (id, title, body, status, project_id, position, created_at, updated_at) VALUES ('t-1', 't', '', 'open', 'project-general', 0, 1, 1);
INSERT INTO github_issue_pushes (ticket_id, owner, repo, create_issue, due_at, attempts) VALUES ('t-1', 'acme', 'app', 0, ?, 0);
INSERT INTO pending_stack_teardowns (machine, slug, strategy, created_at) VALUES ('m-1', 'shop', 'compose', ?)`, now.UnixMilli(), now.UnixNano())
	require.NoError(t, err)
	got, err := CheckInvariants(context.Background(), db, true)
	require.NoError(t, err)
	require.Empty(t, got, "a due time in milliseconds is a time, and so is a teardown's in nanoseconds")
	_, err = db.Exec(`UPDATE tickets SET created_at = ? WHERE id = 't-1'`, now.UnixMilli())
	require.NoError(t, err)
	got, err = CheckInvariants(context.Background(), db, true)
	require.NoError(t, err)
	require.Len(t, got, 1, "milliseconds in a seconds column are past year 9999")
}

// Two tickets each blocked by the other, which two opposite links added at one instant once left behind, are reported.
func TestCheckInvariants_BlockerCycleIsReported(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	_, err := db.Exec(`INSERT INTO tickets (id, title, body, status, project_id, position, created_at, updated_at) VALUES
  ('t-a', 'a', '', 'open', 'project-general', 0, 1, 1), ('t-b', 'b', '', 'open', 'project-general', 1, 1, 1), ('t-c', 'c', '', 'open', 'project-general', 2, 1, 1);
INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('t-a', 'blocked_by', 't-b', 1), ('t-b', 'blocked_by', 't-c', 1)`)
	require.NoError(t, err)
	got, err := CheckInvariants(context.Background(), db, true)
	require.NoError(t, err)
	require.Empty(t, got, "a chain is no cycle")

	_, err = db.Exec(`INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('t-c', 'blocked_by', 't-a', 1)`)
	require.NoError(t, err)
	got, err = CheckInvariants(context.Background(), db, true)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "ticket_blockers_acyclic", got[0].Name)
	require.Equal(t, 3, got[0].Count, "every ticket on the loop")
}

// A save that reads as the newest version adds none but moves the counter; the head rule holds the content, not the number.
func TestCheckInvariants_MemoryHeadIsItsNewestVersionsContent(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	m := &memories.Memory{ID: "m-1", WorkspaceID: "workspace-default", ProjectID: "project-general", Title: "Deploying", Body: "Use the runner.", Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, s.Memories.Create(ctx, m, "web"))
	_, err := s.db.Exec(`UPDATE memories SET version = 2 WHERE id = 'm-1'`)
	require.NoError(t, err)
	got, err := CheckInvariants(ctx, s.db, true)
	require.NoError(t, err)
	require.Empty(t, got, "the counter ran ahead of an unchanged memory")

	_, err = s.db.Exec(`UPDATE memories SET body = 'Changed with no version.' WHERE id = 'm-1'`)
	require.NoError(t, err)
	got, err = CheckInvariants(ctx, s.db, true)
	require.NoError(t, err)
	require.Len(t, got, 1, "a body no version holds is caught")
}

// An expired session stays until its user signs in again and is sent nothing, so only a pair of live ones is a violation.
func TestCheckInvariants_OnePushTokenOnTwoSessions(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("alice", "42", "alice"))
	require.NoError(t, err)
	now := time.Now()
	for _, id := range []string{"old", "new"} {
		require.NoError(t, s.Sessions.CreateSession(ctx, newSessionRecord(id, "alice", "h-"+id, now)))
	}
	_, err = s.db.Exec(`UPDATE sessions SET push_token = 'tok', expires_at = CASE id WHEN 'old' THEN ? ELSE ? END`, now.Add(-time.Hour).Unix(), now.Add(time.Hour).Unix())
	require.NoError(t, err)
	got, err := CheckInvariants(ctx, s.db, true)
	require.NoError(t, err)
	require.Empty(t, got, "the older session expired")

	_, err = s.db.Exec(`UPDATE sessions SET expires_at = ?`, now.Add(time.Hour).Unix())
	require.NoError(t, err)
	got, err = CheckInvariants(ctx, s.db, true)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "sessions_push_token_single", got[0].Name)
	_, err = s.db.Exec(`UPDATE sessions SET push_token = NULL`)
	require.NoError(t, err)
}

// One action both allowed and denied by a rule is reported; the same rule moving two actions apart is not.
func TestCheckInvariants_AnActionAllowedAndDeniedByOneRuleIsReported(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	_, err := db.Exec(`INSERT INTO users (id, login, name, avatar_url, created_at, updated_at) VALUES ('u-alice', 'alice', 'Alice', '', 1, 1);
INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at)
VALUES ('project', 'project-general', 'person', 'u-alice', '["projects:open"]', '["tickets:write"]', 1, 1)`)
	require.NoError(t, err)
	got, err := CheckInvariants(t.Context(), db, true)
	require.NoError(t, err)
	require.Empty(t, got)

	_, err = db.Exec(`UPDATE permission_overwrites SET deny = '["tickets:write","projects:open"]'`)
	require.NoError(t, err)
	got, err = CheckInvariants(t.Context(), db, true)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "permission_overwrites_one_state_each", got[0].Name)
}
