package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var grantedAt = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func newTestCredential(stackID string) *deploy.Credential {
	return &deploy.Credential{
		StackID: stackID, ProjectID: "project-general", GrantedBy: "alice", Rights: []permissions.Action{permissions.DocsRead}, ConversationID: "conv-1", UpdatedAt: grantedAt,
	}
}

// newCredentialStore has stack shop, given its access by alice, with deploy dep-1 under way.
func newCredentialStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	mustCreateUser(t, s, "alice", "alice")
	require.NoError(t, s.Chat.CreateConversation(t.Context(), newTestConversation("conv-1", chat.KindChannel, "shop", "", "alice"), []string{"alice"}))
	seedStackForContainers(t, s, "shop")
	require.NoError(t, s.StackCredentials.Save(t.Context(), newTestCredential("shop")))
	seedDeployOf(t, s, "dep-1", "shop")
	return s
}

// deployAgain ends dep-1 well and starts dep-2.
func deployAgain(t *testing.T, s *Store) {
	t.Helper()
	require.NoError(t, s.Deploys.UpdateStatus(t.Context(), "dep-1", deploy.StatusHealthy))
	seedDeployOf(t, s, "dep-2", "shop")
}

func seedDeployOf(t *testing.T, s *Store, id, stackID string) {
	t.Helper()
	d := newTestDeploy(id)
	d.StackID = stackID
	require.NoError(t, s.Deploys.Create(t.Context(), d))
}

func mint(t *testing.T, s *Store, deployID, tokenID string, at time.Time) bool {
	t.Helper()
	minted, err := s.StackCredentials.Mint(t.Context(), deployID, tokenID, "hash-"+tokenID, at)
	require.NoError(t, err)
	return minted
}

func tokenIDs(t *testing.T, s *Store, stackID string) []string {
	t.Helper()
	tokens, err := s.StackCredentials.Tokens(t.Context(), stackID)
	require.NoError(t, err)
	out := []string{}
	for _, tk := range tokens {
		out = append(out, tk.ID)
	}
	return out
}

func TestStackCredentialsRepo_Save_IsForABaseStackStillInItsProject(t *testing.T) {
	t.Parallel()
	s := newCredentialStore(t)
	seedProject(t, s, "p-2", "workspace-default", "TWO")
	seedCopy(t, s, "copy", "shop", "mini")
	want := newTestCredential("shop")
	want.Rights, want.ConversationID, want.UpdatedAt = []permissions.Action{permissions.DocsRead, permissions.TicketsRead}, "", grantedAt.Add(time.Hour)
	require.NoError(t, s.StackCredentials.Save(t.Context(), want, plainEvent("access.changed")))

	moved := newTestCredential("shop")
	moved.ProjectID = "p-2"
	require.ErrorIs(t, s.StackCredentials.Save(t.Context(), moved), apperrs.ErrConflict)
	require.ErrorIs(t, s.StackCredentials.Save(t.Context(), newTestCredential("copy")), apperrs.ErrConflict, "a branch copy gets none")
	require.Error(t, s.StackCredentials.Save(t.Context(), newTestCredential("shop"), unstorable()))

	got, err := s.StackCredentials.Get(t.Context(), "shop")
	require.NoError(t, err)
	want.GrantedByLogin = "alice"
	assert.Equal(t, want, got)
	require.ErrorIs(t, ign(s.StackCredentials.Get(t.Context(), "copy")), apperrs.ErrNotFound)
	assert.Equal(t, []string{"access.changed"}, outboxTopicsOf(t, s))
}

func TestStackCredentialsRepo_Mint_GivesAnOpenDeployOneToken(t *testing.T) {
	t.Parallel()
	s := newCredentialStore(t)
	seedStackForContainers(t, s, "blog")
	seedDeployOf(t, s, "dep-blog", "blog")
	assert.False(t, mint(t, s, "dep-blog", "tok-blog", grantedAt), "a stack whose access is off")
	assert.False(t, mint(t, s, "gone", "tok-gone", grantedAt))
	assert.True(t, mint(t, s, "dep-1", "tok-1", grantedAt))
	assert.True(t, mint(t, s, "dep-1", "tok-1b", grantedAt.Add(time.Minute)))
	deployAgain(t, s)
	assert.True(t, mint(t, s, "dep-2", "tok-2", grantedAt.Add(time.Hour)))
	assert.Equal(t, []string{"tok-2", "tok-1b"}, tokenIDs(t, s, "shop"), "a deploy asked again gets a new one in its place")

	_, err := s.StackCredentials.Mint(t.Context(), "dep-2", "tok-3", "hash-tok-1b", grantedAt)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Equal(t, []string{"tok-2", "tok-1b"}, tokenIDs(t, s, "shop"), "a refused one leaves the deploy the token it had")
}

func TestStackCredentialsRepo_ADeploysEndDecidesWhichTokensStay(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		status deploy.Status
		want   []string
	}{
		{deploy.StatusHealthy, []string{"tok-2"}},
		{deploy.StatusFailed, []string{"tok-1"}},
		{deploy.StatusRunning, []string{"tok-2", "tok-1"}},
	} {
		t.Run(string(tt.status), func(t *testing.T) {
			t.Parallel()
			s := newCredentialStore(t)
			mint(t, s, "dep-1", "tok-1", grantedAt)
			deployAgain(t, s)
			mint(t, s, "dep-2", "tok-2", grantedAt.Add(time.Hour))
			require.NoError(t, s.Deploys.UpdateStatus(t.Context(), "dep-2", tt.status))
			assert.Equal(t, tt.want, tokenIDs(t, s, "shop"))
			minted := mint(t, s, "dep-2", "tok-3", grantedAt)
			assert.Equal(t, tt.status == deploy.StatusRunning, minted, "a deploy that ended gets none")
		})
	}
}

func TestStackCredentialsRepo_ByHash_StopsWithWhatGaveItItsAccess(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(*testing.T, *Store) error
	}{
		{"the access was taken back", func(t *testing.T, s *Store) error {
			return s.StackCredentials.Delete(t.Context(), "shop", plainEvent("access.off"))
		}},
		{"the stack moved to another project", func(t *testing.T, s *Store) error {
			seedProject(t, s, "p-2", "workspace-default", "TWO")
			return ign(s.db.ExecContext(t.Context(), `UPDATE stacks SET project_id = 'p-2' WHERE id = 'shop'`))
		}},
		{"the workspace was archived", func(t *testing.T, s *Store) error {
			return s.Workspaces.SetArchived(t.Context(), "workspace-default", &grantedAt, grantedAt)
		}},
		{"the giver's account was closed", func(t *testing.T, s *Store) error {
			return s.Users.SetAccountStatus(t.Context(), "alice", auth.AccountDisabled)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newCredentialStore(t)
			mint(t, s, "dep-1", "tok-1", grantedAt)
			use, err := s.StackCredentials.ByHash(t.Context(), "hash-tok-1")
			require.NoError(t, err)
			want := *newTestCredential("shop")
			want.UpdatedAt = time.Time{}
			assert.Equal(t, &deploy.CredentialUse{Credential: want, TokenID: "tok-1", StackName: "shop", WorkspaceID: "workspace-default"}, use)

			require.NoError(t, tt.change(t, s))

			require.ErrorIs(t, ign(s.StackCredentials.ByHash(t.Context(), "hash-tok-1")), apperrs.ErrNotFound)
		})
	}
}

func TestStackCredentialsRepo_Delete_TakesItsTokensUnlessNobodyCanBeTold(t *testing.T) {
	t.Parallel()
	s := newCredentialStore(t)
	mint(t, s, "dep-1", "tok-1", grantedAt)
	require.Error(t, s.StackCredentials.Delete(t.Context(), "shop", unstorable()))
	assert.Equal(t, []string{"tok-1"}, tokenIDs(t, s, "shop"))
	require.NoError(t, s.StackCredentials.Delete(t.Context(), "shop", plainEvent("access.off")))
	assert.Empty(t, tokenIDs(t, s, "shop"))
	require.ErrorIs(t, ign(s.StackCredentials.Get(t.Context(), "shop")), apperrs.ErrNotFound)
	assert.Equal(t, []string{"access.off"}, outboxTopicsOf(t, s))
}

func TestStackCredentialsRepo_Touch_ShowsWhenATokenWasLastUsed(t *testing.T) {
	t.Parallel()
	s := newCredentialStore(t)
	mint(t, s, "dep-1", "tok-1", grantedAt)
	used := grantedAt.Add(time.Hour)
	require.NoError(t, s.StackCredentials.Touch(t.Context(), "tok-1", used))
	tokens, err := s.StackCredentials.Tokens(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, []deploy.CredentialToken{{ID: "tok-1", DeployID: "dep-1", CreatedAt: grantedAt, LastUsedAt: &used}}, tokens)
	use, err := s.StackCredentials.ByHash(t.Context(), "hash-tok-1")
	require.NoError(t, err)
	assert.Equal(t, &used, use.LastUsedAt)
}

func TestStackCredentialsRepo_CountWrite_HoldsAStackToItsCapADay(t *testing.T) {
	t.Parallel()
	s := newCredentialStore(t)
	midnight := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	for i, tt := range []struct {
		stack string
		at    time.Time
		want  bool
	}{
		{"shop", midnight.Add(-time.Hour), true}, {"shop", midnight.Add(-time.Second), true}, {"shop", midnight.Add(-time.Second), false},
		{"shop", midnight, true}, {"shop", midnight, true}, {"shop", midnight.Add(23 * time.Hour), false}, {"gone", midnight, false},
	} {
		under, err := s.StackCredentials.CountWrite(t.Context(), tt.stack, tt.at, 2)
		require.NoError(t, err)
		assert.Equal(t, tt.want, under, "write %d", i)
	}
}

func TestStackCredentialsRepo_RightsThatCannotBeReadGiveNone(t *testing.T) {
	t.Parallel()
	s := newCredentialStore(t)
	mint(t, s, "dep-1", "tok-1", grantedAt)
	_, err := s.db.ExecContext(t.Context(), `UPDATE stack_credentials SET rights = '{'`)
	require.NoError(t, err)
	c, err := s.StackCredentials.Get(t.Context(), "shop")
	require.ErrorContains(t, err, "read rights of stack shop")
	assert.Nil(t, c)
	use, err := s.StackCredentials.ByHash(t.Context(), "hash-tok-1")
	require.ErrorContains(t, err, "read rights of stack shop")
	assert.Nil(t, use)
}
