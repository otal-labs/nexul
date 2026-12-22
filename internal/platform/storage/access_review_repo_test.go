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

func TestUsersRepo_AccessReview_KeepsTheLastSignInOnceEverySessionEnded(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	reviewPerson(t, s, "alice", "active", 300, 40)
	require.NoError(t, s.Sessions.CreateSession(ctx, newSessionRecord("alice-now", "alice", "h-now", time.Unix(daysAgo(1), 0).UTC())))
	require.NoError(t, s.Sessions.DeleteSession(ctx, "alice-now", "alice"))
	require.NoError(t, s.Sessions.DeleteSession(ctx, "ses-alice", "alice"), "the older session ends last")
	reviewPerson(t, s, "bob", "active", 300, 40)
	require.NoError(t, s.Sessions.DeleteOtherSessions(ctx, "bob", ""))
	reviewPerson(t, s, "carol", "active", 300, -1)
	reviewPerson(t, s, "dave", "active", 3, -1)

	cutoff, grantAfter := reviewWindow()
	people, _, err := s.Users.AccessReview(ctx, reviewNow, cutoff, grantAfter, paging.Window{Limit: 50})
	require.NoError(t, err)
	require.Len(t, people, 4)
	byID := map[string]auth.AccessReviewPerson{}
	for _, p := range people {
		byID[p.ID] = p
	}
	require.NotNil(t, byID["alice"].SignedInAt)
	assert.Equal(t, daysAgo(1), byID["alice"].SignedInAt.Unix(), "the newest activity, whichever session ended last")
	assert.False(t, byID["alice"].Stale, "signed in yesterday, then signed out everywhere")
	require.NotNil(t, byID["bob"].SignedInAt)
	assert.Equal(t, daysAgo(40), byID["bob"].SignedInAt.Unix())
	assert.True(t, byID["bob"].Stale, "signed out, and last signed in before the window")
	assert.Nil(t, byID["carol"].SignedInAt)
	assert.True(t, byID["carol"].Stale, "never signed in counts from when the account was made")
	assert.False(t, byID["dave"].Stale, "made 3 days ago")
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

// One of every credential kind, plus a revoked, expired or deleted one of each kind that has such a state.
func TestUsersRepo_AccessReviewCredentials_ListsEveryLiveKindStaleFirstInOneStatement(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	reviewPerson(t, s, "alice", "active", 300, 1)
	reviewProject(t, s, "project-a", "ACME")
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := s.db.ExecContext(t.Context(), query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO integration_installs (id, name, trust_tier, webhook_url, webhook_secret, scopes, created_by, created_at) VALUES ('int-1', 'Acme CRM', 'basic', '', 'whsec', '[]', 'alice', ?)`, daysAgo(100))
	exec(`INSERT INTO integration_tokens (id, install_id, token_hash, prefix, created_at, last_used_at) VALUES ('itok-1', 'int-1', 'hash-i1', 'nxi_x', ?, ?)`, daysAgo(100), daysAgo(40))
	exec(`INSERT INTO integration_tokens (id, install_id, token_hash, prefix, created_at, revoked_at) VALUES ('itok-revoked', 'int-1', 'hash-i2', 'nxi_y', ?, ?)`, daysAgo(100), daysAgo(1))
	exec(`INSERT INTO automations (id, name, kind, token_hash, created_by, created_at, updated_at, workspace_id) VALUES ('auto-1', 'Close stale', 'custom', 'hash-a1', 'alice', ?, ?, 'workspace-default')`, daysAgo(10), daysAgo(10))
	exec(`INSERT INTO automations (id, name, kind, token_hash, token_revoked_at, created_at, updated_at, workspace_id) VALUES ('auto-revoked', 'Old', 'custom', 'hash-a2', ?, ?, ?, 'workspace-default')`, daysAgo(1), daysAgo(10), daysAgo(10))
	exec(`INSERT INTO docs (id, title, body, created_at, updated_at, project_id) VALUES ('doc-1', 'Runbook', '', 1, 1, 'project-a'), ('doc-gone', 'Gone', '', 1, 1, 'project-a')`)
	exec(`UPDATE docs SET deleted_at = 1 WHERE id = 'doc-gone'`)
	exec(`INSERT INTO doc_share_links (id, doc_id, token_hash, created_by, created_at, expires_at, last_used_on) VALUES ('share-1', 'doc-1', 'h1', 'alice', ?, ?, '2026-12-09')`, daysAgo(5), daysAgo(-5))
	exec(`INSERT INTO doc_share_links (id, doc_id, token_hash, created_by, created_at, expires_at) VALUES ('share-expired', 'doc-1', 'h2', 'alice', ?, ?)`, daysAgo(5), daysAgo(1))
	exec(`INSERT INTO doc_share_links (id, doc_id, token_hash, created_by, created_at, expires_at) VALUES ('share-trashed', 'doc-gone', 'h3', 'alice', ?, ?)`, daysAgo(5), daysAgo(-5))
	exec(`INSERT INTO doc_folders (id, project_id, name, created_at, updated_at) VALUES ('folder-1', 'project-a', 'Handbook', 1, 1)`)
	exec(`INSERT INTO doc_publications (folder_id, site, published_by, published_at) VALUES ('folder-1', 'handbook', 'alice', ?)`, daysAgo(3))
	exec(`INSERT INTO calendar_feeds (user_id, secret_hash, created_at) VALUES ('alice', 'feed-hash', ?)`, daysAgo(2))
	exec(`INSERT INTO notification_destinations (id, workspace_id, name, kind, url, owner_id, created_at, updated_at) VALUES ('dest-1', 'workspace-default', 'Ops hook', 'webhook', 'https://example.com/hook', 'alice', ?, ?)`, daysAgo(4), daysAgo(4))
	exec(`INSERT INTO ci_report_tokens (project_id, token_hash, created_by, created_at) VALUES ('project-a', 'ci-hash', 'alice', ?)`, daysAgo(200))
	exec(`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('chan-1', 'workspace-default', 'channel', 'support', 'alice', 1, 1)`)
	exec(`INSERT INTO botwebhooks (id, conversation_id, name, token, created_by, created_at, updated_at, kind) VALUES ('bot-mail', 'chan-1', 'Support inbox', 't1', 'alice', ?, ?, 'email'), ('bot-hook', 'chan-1', 'Deploy hook', 't2', 'alice', ?, ?, 'webhook'), ('bot-deleted', 'chan-1', 'Old inbox', 't3', 'alice', ?, ?, 'email')`,
		daysAgo(6), daysAgo(6), daysAgo(6), daysAgo(6), daysAgo(6), daysAgo(6))
	exec(`UPDATE botwebhooks SET deleted_at = 1 WHERE id = 'bot-deleted'`)
	exec(`INSERT INTO status_pages (project_id, title, updated_by, updated_at) VALUES ('project-a', 'Acme status', 'gone-user', ?)`, daysAgo(7))

	cutoff, _ := reviewWindow()
	got, total, err := s.Users.AccessReviewCredentials(t.Context(), reviewNow, cutoff, paging.Window{Limit: 50})
	require.NoError(t, err)
	assert.Equal(t, 9, total)
	byKind := map[string]auth.AccessReviewCredential{}
	order := make([]string, len(got))
	for i, c := range got {
		byKind[c.Kind], order[i] = c, c.ID
	}
	assert.Equal(t, []string{"project-a", "itok-1", "auto-1", "alice", "share-1", "bot-mail", "dest-1", "folder-1", "project-a"}, order,
		"the CI token unused since it was made and the integration token unused for 40 days first, then by kind")
	assert.True(t, byKind["ci_report_token"].Stale)
	assert.True(t, byKind["integration_token"].Stale)
	assert.Equal(t, time.Unix(daysAgo(40), 0).UTC(), *byKind["integration_token"].LastUsedAt)
	assert.Equal(t, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), *byKind["doc_share_link"].LastUsedAt)
	assert.False(t, byKind["doc_share_link"].Stale)
	assert.Equal(t, auth.AccessReviewCredential{
		Kind: "doc_share_link", ID: "share-1", Name: "Runbook", Place: "project-a", WorkspaceSlug: "default", ProjectID: "project-a", TargetID: "doc-1",
		MadeBy: &auth.AccessReviewMaker{ID: "alice", Login: "alice", Name: "Name alice"}, CreatedAt: time.Unix(daysAgo(5), 0).UTC(),
		TracksUse: true, LastUsedAt: byKind["doc_share_link"].LastUsedAt,
	}, byKind["doc_share_link"])
	assert.False(t, byKind["automation_token"].TracksUse, "an automation token's use is not recorded")
	assert.False(t, byKind["automation_token"].Stale, "so it is never called stale")
	assert.Nil(t, byKind["status_page"].MadeBy, "a maker whose account is gone shows none")
	assert.Equal(t, "chan-1", byKind["email_bot"].TargetID)

	page, total, err := s.Users.AccessReviewCredentials(t.Context(), reviewNow, cutoff, paging.Window{Offset: 8, Limit: 5})
	require.NoError(t, err)
	assert.Equal(t, 9, total)
	require.Len(t, page, 1)

	st.Reset()
	_, _, err = s.Users.AccessReviewCredentials(t.Context(), reviewNow, cutoff, paging.Window{Limit: 50})
	require.NoError(t, err)
	assert.Equal(t, int64(1), st.Count(), "one statement reads the page and its total")
}
