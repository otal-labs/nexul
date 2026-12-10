package storage

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

var reviewNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func daysAgo(n int) int64 { return reviewNow.AddDate(0, 0, -n).Unix() }

// reviewPerson writes an account created createdDaysAgo, signed in signedInDaysAgo (negative: never), as status.
func reviewPerson(t *testing.T, s *Store, id, status string, createdDaysAgo, signedInDaysAgo int) {
	t.Helper()
	_, err := s.db.ExecContext(t.Context(), `INSERT INTO users (id, login, name, account_status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, id, "Name "+id, status, daysAgo(createdDaysAgo), daysAgo(createdDaysAgo))
	require.NoError(t, err)
	if signedInDaysAgo < 0 {
		return
	}
	_, err = s.db.ExecContext(t.Context(), `INSERT INTO sessions (id, user_id, token_hash, client, created_at, last_active_at, expires_at) VALUES (?, ?, ?, 'web', ?, ?, ?)`,
		"ses-"+id, id, "hash-ses-"+id, daysAgo(signedInDaysAgo), daysAgo(signedInDaysAgo), reviewNow.AddDate(0, 1, 0).Unix())
	require.NoError(t, err)
}

// reviewToken writes a token of userID last used usedDaysAgo (negative: never, made 45 days ago); extra sets more columns.
func reviewToken(t *testing.T, s *Store, id, userID string, usedDaysAgo int, extra string) {
	t.Helper()
	used := any(daysAgo(usedDaysAgo))
	if usedDaysAgo < 0 {
		used = nil
	}
	_, err := s.db.ExecContext(t.Context(), `INSERT INTO personal_access_tokens (id, user_id, name, token_hash, prefix, created_at, last_used_at) VALUES (?, ?, ?, ?, 'nxp_secret', ?, ?)`,
		id, userID, "token "+id, "hash-"+id, daysAgo(45), used)
	require.NoError(t, err)
	if extra != "" {
		_, err = s.db.ExecContext(t.Context(), `UPDATE personal_access_tokens SET `+extra+` WHERE id = ?`, id)
		require.NoError(t, err)
	}
}

// reviewProject writes a project keyed key in the default workspace.
func reviewProject(t *testing.T, s *Store, id, key string) {
	t.Helper()
	_, err := s.db.ExecContext(t.Context(), `INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES (?, ?, ?, 0, 'workspace-default', 1, 1)`, id, id, key)
	require.NoError(t, err)
}

// reviewWindow is the review's 30 days, with an MCP client's grant live while its refresh token is.
func reviewWindow() (cutoff, grantAfter time.Time) {
	return reviewNow.AddDate(0, 0, -30), reviewNow.Add(time.Hour - 30*24*time.Hour)
}

func TestUsersRepo_AccessReview_PutsTheStaleFirstAndShowsOnlyLiveTokens(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	reviewPerson(t, s, "alice", "active", 300, 1)
	makeOwner(t, s, "alice", "workspace-default")
	reviewToken(t, s, "alice-cli", "alice", 2, "")
	reviewToken(t, s, "alice-revoked", "alice", 90, fmt.Sprintf("revoked_at = %d", daysAgo(80)))
	reviewToken(t, s, "alice-expired", "alice", 90, fmt.Sprintf("expires_at = %d", daysAgo(1)))
	reviewToken(t, s, "alice-run", "alice", 90, "run_trail_id = 'trail-1'")
	reviewPerson(t, s, "bob", "active", 300, 40)
	reviewPerson(t, s, "carol", "active", 300, 0)
	reviewProject(t, s, "project-a", "ACME")
	reviewToken(t, s, "carol-laptop", "carol", -1, "computer_id = 'computer-1', project_ids = '[\"project-a\",\"project-gone\"]'")
	reviewPerson(t, s, "gina", "active", 300, 0)
	reviewToken(t, s, "gina-app", "gina", 40, fmt.Sprintf("oauth_client_id = 'client-1', refresh_hash = 'refresh-1', expires_at = %d", reviewNow.Add(-2*time.Hour).Unix()))
	reviewToken(t, s, "gina-app-idle", "gina", 40, fmt.Sprintf("oauth_client_id = 'client-1', refresh_hash = 'refresh-2', expires_at = %d", daysAgo(31)))
	reviewPerson(t, s, "hank", "active", 300, -1)
	reviewToken(t, s, "hank-ci", "hank", 1, "")
	reviewPerson(t, s, "dave", "disabled", 300, 200)
	reviewPerson(t, s, "erin", "removed", 300, 200)
	reviewPerson(t, s, "frank", "active", 3, -1)

	cutoff, grantAfter := reviewWindow()
	people, total, err := s.Users.AccessReview(t.Context(), reviewNow, cutoff, grantAfter, paging.Window{Limit: 50})
	require.NoError(t, err)

	assert.Equal(t, 7, total, "a removed account holds nothing to review")
	order := make([]string, len(people))
	for i, p := range people {
		order[i] = p.ID
	}
	assert.Equal(t, []string{"bob", "carol", "gina", "frank", "hank", "dave", "alice"}, order, "stale first, then the longest unseen")
	byID := map[string]auth.AccessReviewPerson{}
	for _, p := range people {
		byID[p.ID] = p
	}
	assert.True(t, byID["bob"].Stale, "no sign-in for 40 days")
	assert.True(t, byID["carol"].Stale, "signed in today but holds a token unused for 45 days")
	assert.False(t, byID["frank"].Stale, "a new account that has not signed in yet")
	assert.False(t, byID["dave"].Stale, "a disabled account cannot sign in")
	assert.False(t, byID["hank"].Stale, "never signed in, but its token was used yesterday")
	require.Len(t, byID["gina"].Tokens, 1, "a grant whose refresh token still mints is held; one idle past it is not")
	assert.Equal(t, "oauth", byID["gina"].Tokens[0].Kind)
	assert.True(t, byID["gina"].Tokens[0].Stale, "an app sign-in unused for 40 days")
	assert.True(t, byID["gina"].Stale)
	assert.Nil(t, byID["frank"].SignedInAt)

	require.Len(t, byID["alice"].Tokens, 1, "revoked, expired and a run's own tokens are not held")
	assert.Equal(t, "alice-cli", byID["alice"].Tokens[0].ID)
	assert.False(t, byID["alice"].Tokens[0].Stale)
	assert.Equal(t, []auth.AccessReviewRole{{WorkspaceName: "Default", RoleName: "Owner", IsOwner: true}}, byID["alice"].Roles)

	laptop := byID["carol"].Tokens[0]
	assert.Equal(t, "computer", laptop.Kind)
	assert.Equal(t, []string{"project-a", "project-gone"}, laptop.ProjectIDs)
	assert.Equal(t, []string{"ACME"}, laptop.ProjectKeys, "a deleted project has no key to show")
	assert.True(t, laptop.Stale)
	assert.Nil(t, laptop.LastUsedAt)

	second, _, err := s.Users.AccessReview(t.Context(), reviewNow, cutoff, grantAfter, paging.Window{Offset: 6, Limit: 2})
	require.NoError(t, err)
	require.Len(t, second, 1)
	assert.Equal(t, "alice", second[0].ID, "the page is cut in SQL, in the same order")
}

func TestUsersRepo_AccessReview_ReadsAPageInTheSameStatementsAtAnySize(t *testing.T) {
	t.Parallel()
	read := func(n int) int64 {
		s, st := newCountedStore(t)
		reviewProject(t, s, "project-x", "ACME")
		for i := range n {
			id := fmt.Sprintf("person-%03d", i)
			reviewPerson(t, s, id, "active", 300, i%60)
			makeOwner(t, s, id, "workspace-default")
			reviewToken(t, s, id+"-a", id, i%90, "project_ids = '[\"project-x\"]'")
			reviewToken(t, s, id+"-b", id, -1, "computer_id = 'c-"+id+"'")
		}
		st.Reset()
		cutoff, grantAfter := reviewWindow()
		people, _, err := s.Users.AccessReview(t.Context(), reviewNow, cutoff, grantAfter, paging.Window{Limit: 50})
		require.NoError(t, err)
		require.Len(t, people, min(n, 50))
		require.Len(t, people[0].Tokens, 2)
		require.Contains(t, [][]string{people[0].Tokens[0].ProjectKeys, people[0].Tokens[1].ProjectKeys}, []string{"ACME"})
		return st.Count()
	}
	assert.Equal(t, read(3), read(40), "statements for 3 and 40 people with two tokens, a role and a project each")
}
