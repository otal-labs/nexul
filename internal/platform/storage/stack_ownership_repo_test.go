package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestStackOwnershipRepo_StoresPeopleByIDAndReplacesTheWholeOwnership(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	seedStackForContainers(t, s, "stack-1")

	got, err := s.StackOwnership.Ownership(ctx, "stack-1")
	require.NoError(t, err)
	assert.Zero(t, got, "a stack with none files tickets as before")

	set := deploy.Ownership{Owner: "alice", OwnerID: "u-a", CodeOwners: true, Rules: []deploy.OwnerRule{{Service: "web", Owner: "bob", OwnerID: "u-b"}, {Path: "src/", OwnerID: "u-a"}, {Team: "@acme/web", Role: "r-1"}}}
	evt := eventbus.OutboxEvent{ID: "e-1", Topic: deploy.TopicOwnershipChanged, Payload: deploy.OwnershipChangedEvent{StackID: "stack-1"}}
	require.NoError(t, s.StackOwnership.SetOwnership(ctx, "stack-1", set, time.Unix(100, 0), evt))
	got, err = s.StackOwnership.Ownership(ctx, "stack-1")
	require.NoError(t, err)
	assert.Equal(t, deploy.Ownership{OwnerID: "u-a", CodeOwners: true, Rules: []deploy.OwnerRule{{Service: "web", OwnerID: "u-b"}, {Path: "src/", OwnerID: "u-a"}, {Team: "@acme/web", Role: "r-1"}}}, got,
		"logins are never stored, so a login change follows the person")
	var n int
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE topic = ?`, deploy.TopicOwnershipChanged).Scan(&n))
	assert.Equal(t, 1, n, "the change and its event commit together")

	require.NoError(t, s.StackOwnership.SetOwnership(ctx, "stack-1", deploy.Ownership{OwnerRole: "r-1"}, time.Unix(200, 0)))
	got, err = s.StackOwnership.Ownership(ctx, "stack-1")
	require.NoError(t, err)
	assert.Equal(t, deploy.Ownership{OwnerRole: "r-1", Rules: []deploy.OwnerRule{}}, got)

	require.Error(t, s.StackOwnership.SetOwnership(ctx, "gone", set, time.Unix(300, 0)), "only a stack that exists has ownership")
}

func TestStackOwnershipRepo_MapsGitHubLoginsOnlyThroughLinkedAccounts(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	for _, id := range []auth.Identity{
		{UserID: "u-a", Provider: auth.ProviderGitHub, ProviderUserID: "1", Login: "Alice-GH"},
		// bob's Nexul login is a GitHub login he never linked: CODEOWNERS naming it must not reach him.
		{UserID: "u-b", Provider: auth.ProviderGoogle, ProviderUserID: "2", Login: "bob-gh"},
		{UserID: "u-c", Provider: auth.ProviderGitHub, ProviderUserID: "3", Login: "carol"},
		{UserID: "u-d", Provider: auth.ProviderGitHub, ProviderUserID: "4", Login: "dan"},
	} {
		_, _, err := s.Users.UpsertUser(ctx, &id)
		require.NoError(t, err)
	}
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u-c", auth.AccountRemoved))
	require.NoError(t, s.Users.SetAccountStatus(ctx, "u-d", auth.AccountDisabled))

	users, err := s.StackOwnership.GitHubUsers(ctx, []string{"alice-gh", "bob-gh"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"alice-gh": "u-a"}, users)

	logins, err := s.StackOwnership.Logins(ctx, []string{"u-a", "u-b", "u-c", "u-d", "u-none"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"u-a": "Alice-GH", "u-b": "bob-gh"}, logins, "a removed or disabled account names nobody")
}
