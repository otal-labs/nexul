package automations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

func newTestService(repo Repo, perm PermissionGate) *Service {
	s := NewService(repo, perm)
	s.now = func() time.Time { return time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC) }
	return s
}

func TestService_Create(t *testing.T) {
	t.Run("mints a custom automation with a token returned once", func(t *testing.T) {
		s := newTestService(newFakeRepo(), allowAll("owner"))
		a, token, err := s.Create(context.Background(), "owner", "ws-1", "My automation", []string{"tickets:write"})
		require.NoError(t, err)
		assert.Equal(t, "My automation", a.Name)
		assert.Equal(t, KindCustom, a.Kind)
		assert.False(t, a.Enabled)
		assert.True(t, strings.HasPrefix(token, tokenPrefix))
		assert.NotEmpty(t, a.TokenHash)
		assert.NotEmpty(t, a.TokenPrefix)
		assert.Nil(t, a.TokenRevokedAt)
	})
	t.Run("unknown scope is rejected when a resolver is wired", func(t *testing.T) {
		svc := NewService(newFakeRepo(), allowAll("creator-1"))
		svc.SetGateway(nil, func([]string) ([]string, error) { return nil, apperrs.ErrInvalid })
		_, _, err := svc.Create(context.Background(), "creator-1", "ws-1", "typo", []string{"ticket:write"})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})

	t.Run("stored scopes are the resolver's effective set", func(t *testing.T) {
		svc := NewService(newFakeRepo(), allowAll("creator-1"))
		svc.SetGateway(nil, func([]string) ([]string, error) { return []string{"tickets:write", "tickets:read"}, nil })
		a, _, err := svc.Create(context.Background(), "creator-1", "ws-1", "expanded", []string{"tickets:write"})
		require.NoError(t, err)
		assert.Equal(t, []string{"tickets:write", "tickets:read"}, a.Scopes)
	})

	t.Run("no scopes is invalid", func(t *testing.T) {
		s := newTestService(newFakeRepo(), allowAll("owner"))
		_, _, err := s.Create(context.Background(), "owner", "ws-1", "x", nil)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("empty name is invalid", func(t *testing.T) {
		s := newTestService(newFakeRepo(), allowAll("owner"))
		_, _, err := s.Create(context.Background(), "owner", "ws-1", "  ", []string{"tickets:read"})
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("no actor is unauthorized", func(t *testing.T) {
		s := newTestService(newFakeRepo(), allowAll("owner"))
		_, _, err := s.Create(context.Background(), "", "ws-1", "x", []string{"tickets:read"})
		assert.True(t, errors.Is(err, apperrs.ErrUnauthorized))
	})
	t.Run("actor without automations:write is forbidden", func(t *testing.T) {
		s := newTestService(newFakeRepo(), newFakePerm(nil))
		_, _, err := s.Create(context.Background(), "alice", "ws-1", "x", []string{"tickets:read"})
		assert.True(t, errors.Is(err, apperrs.ErrForbidden))
	})
}

func TestService_ListAndGet(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	t.Run("list requires automations:read", func(t *testing.T) {
		_, err := s.List(context.Background(), "owner", "")
		require.NoError(t, err)
		_, err = s.List(context.Background(), "alice", "ws-1")
		assert.True(t, errors.Is(err, apperrs.ErrForbidden))
		list, err := s.List(context.Background(), "alice", "")
		require.NoError(t, err)
		assert.Empty(t, list, "across workspaces, the ones alice cannot read are left out")
	})
	t.Run("get returns the created automation", func(t *testing.T) {
		got, err := s.Get(context.Background(), "owner", created.ID)
		require.NoError(t, err)
		assert.Equal(t, created.ID, got.ID)
	})
	t.Run("an automation token reads without a creator holding automations:read", func(t *testing.T) {
		ctx := identity.WithActor(context.Background(), identity.Actor{Automation: &identity.AutomationRef{ID: created.ID}})
		got, err := s.Get(ctx, "", created.ID)
		require.NoError(t, err)
		assert.Equal(t, created.ID, got.ID)
		_, err = s.SetEnabled(ctx, "", created.ID, true)
		require.ErrorIs(t, err, apperrs.ErrUnauthorized, "only reads are identity; writes still need a permitted actor")
	})

	t.Run("get unknown id is not found", func(t *testing.T) {
		_, err := s.Get(context.Background(), "owner", "nope")
		assert.True(t, errors.Is(err, apperrs.ErrNotFound))
	})
}

func TestService_Get_SaysWhetherThePoolHoldsReferencesWithoutNamingThem(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	pool := NewSecretsService(newFakeSecretsRepo(), allowAll("owner"))
	s.SetSecrets(pool)
	created, _, err := s.Create(ctx, "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	require.NoError(t, pool.Set(ctx, "owner", "ws-1", "DATABASE_URL", "postgres://db.example.com/app"))

	got, err := s.Get(ctx, "owner", created.ID)
	require.NoError(t, err)
	assert.False(t, got.PoolHasReferences, "a URL is a literal, not a reference")

	require.NoError(t, pool.Set(ctx, "owner", "ws-1", "DB_PASSWORD", "op://Acme/db/password"))
	got, err = s.Get(ctx, "owner", created.ID)
	require.NoError(t, err)
	assert.True(t, got.PoolHasReferences)
	body, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "op://")
	assert.NotContains(t, string(body), "DB_PASSWORD")
}

func TestService_ListAndGet_CarryHealth(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	seq := 3
	want := Health{LastRun: &LastRun{Outcome: RunOutcomeFailure, Error: "boom"}, Runs7d: RunCounts{Total: 4, Failed: 1}, PendingVersion: &seq}
	repo.health = map[string]Health{created.ID: want}

	list, err := s.List(context.Background(), "owner", "ws-1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, want, list[0].Health)
	got, err := s.Get(context.Background(), "owner", created.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got.Health)

	repo.healthErr = errors.New("disk gone")
	_, err = s.List(context.Background(), "owner", "ws-1")
	require.ErrorContains(t, err, "disk gone")
	_, err = s.Get(context.Background(), "owner", created.ID)
	require.ErrorContains(t, err, "disk gone")
}

// A run stored before errors were masked on the way in shows its last error masked.
func TestService_List_MasksTheLastRunsError(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	secret := "ghp_" + strings.Repeat("a", 36)
	repo.health = map[string]Health{created.ID: {LastRun: &LastRun{Outcome: RunOutcomeCrash, Error: "denied " + secret}}}

	list, err := s.List(context.Background(), "owner", "ws-1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Contains(t, list[0].LastRun.Error, "denied ")
	assert.NotContains(t, list[0].LastRun.Error, secret)
}

func TestService_SetEnabled(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	require.False(t, created.Enabled)

	a, err := s.SetEnabled(context.Background(), "owner", created.ID, true)
	require.NoError(t, err)
	assert.True(t, a.Enabled)

	t.Run("no-op when already at the target state", func(t *testing.T) {
		a2, err := s.SetEnabled(context.Background(), "owner", created.ID, true)
		require.NoError(t, err)
		assert.Equal(t, a.UpdatedAt, a2.UpdatedAt)
	})
	t.Run("requires automations:write", func(t *testing.T) {
		_, err := s.SetEnabled(context.Background(), "alice", created.ID, false)
		assert.True(t, errors.Is(err, apperrs.ErrForbidden))
	})
}

func TestService_UpdateConfigValues(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	t.Run("replaces config values", func(t *testing.T) {
		a, err := s.UpdateConfigValues(context.Background(), "owner", created.ID, json.RawMessage(`{"status":"done"}`))
		require.NoError(t, err)
		assert.JSONEq(t, `{"status":"done"}`, string(a.ConfigValues))
	})
	t.Run("invalid JSON is rejected", func(t *testing.T) {
		_, err := s.UpdateConfigValues(context.Background(), "owner", created.ID, json.RawMessage(`{not json`))
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestService_Delete(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	require.NoError(t, s.Delete(context.Background(), "owner", created.ID))
	_, err = s.Get(context.Background(), "owner", created.ID)
	assert.True(t, errors.Is(err, apperrs.ErrNotFound))
}

func TestService_Delete_RefusesAShippedDefault(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	require.NoError(t, repo.Create(context.Background(), &Automation{
		ID: "default-ticket-finished", WorkspaceID: "ws-1", Name: "Ticket finished", Kind: KindDefault, Scopes: []string{"tickets:write"},
		TokenHash: "h", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))

	err := s.Delete(context.Background(), "owner", "default-ticket-finished")
	assert.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = s.Get(context.Background(), "owner", "default-ticket-finished")
	assert.NoError(t, err)
}

func TestService_TokenLifecycle(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, firstToken, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	t.Run("mint rotates the token", func(t *testing.T) {
		a, secondToken, err := s.MintToken(context.Background(), "owner", created.ID)
		require.NoError(t, err)
		assert.NotEqual(t, firstToken, secondToken)
		assert.Nil(t, a.TokenRevokedAt)
	})
	t.Run("revoke marks it revoked immediately", func(t *testing.T) {
		a, err := s.RevokeToken(context.Background(), "owner", created.ID)
		require.NoError(t, err)
		require.NotNil(t, a.TokenRevokedAt)
	})
	t.Run("revoking an already-revoked token is a no-op", func(t *testing.T) {
		before, err := s.Get(context.Background(), "owner", created.ID)
		require.NoError(t, err)
		after, err := s.RevokeToken(context.Background(), "owner", created.ID)
		require.NoError(t, err)
		assert.Equal(t, before.TokenRevokedAt, after.TokenRevokedAt)
	})
	t.Run("minting again clears the revoked flag", func(t *testing.T) {
		a, _, err := s.MintToken(context.Background(), "owner", created.ID)
		require.NoError(t, err)
		assert.Nil(t, a.TokenRevokedAt)
	})
}

func TestService_SyncFromCode(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "placeholder", []string{"tickets:read"})
	require.NoError(t, err)

	a, err := s.SyncFromCode(context.Background(), created.ID, "Ticket finished", "Moves finished tickets to done", []string{"ticket.finished"}, json.RawMessage(`{"status":{"type":"string"}}`))
	require.NoError(t, err)
	assert.Equal(t, "Ticket finished", a.Name)
	assert.Equal(t, "Moves finished tickets to done", a.Description)
	assert.Equal(t, []string{"ticket.finished"}, a.Subscriptions)
	assert.JSONEq(t, `{"status":{"type":"string"}}`, string(a.ConfigSchema))

	t.Run("empty schema keeps the existing one", func(t *testing.T) {
		a2, err := s.SyncFromCode(context.Background(), created.ID, "Ticket finished", "desc", []string{"ticket.finished"}, nil)
		require.NoError(t, err)
		assert.JSONEq(t, `{"status":{"type":"string"}}`, string(a2.ConfigSchema))
	})
	t.Run("blank name after sync is invalid", func(t *testing.T) {
		_, err := s.SyncFromCode(context.Background(), created.ID, "  ", "desc", nil, nil)
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestService_AuthenticateToken(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, token, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	t.Run("a switched-off automation's token is refused, saying why", func(t *testing.T) {
		_, err := s.AuthenticateToken(context.Background(), token)
		require.ErrorIs(t, err, apperrs.ErrUnauthorized)
		assert.Contains(t, err.Error(), "switched off")
	})
	t.Run("a switched-off automation's own token may still dial in", func(t *testing.T) {
		a, err := s.AuthenticateDialin(context.Background(), token)
		require.NoError(t, err)
		assert.Equal(t, created.ID, a.ID)
	})
	_, err = s.SetEnabled(context.Background(), "owner", created.ID, true)
	require.NoError(t, err)

	t.Run("valid token resolves the automation", func(t *testing.T) {
		a, err := s.AuthenticateToken(context.Background(), token)
		require.NoError(t, err)
		assert.Equal(t, created.ID, a.ID)
	})
	t.Run("empty token is unauthorized", func(t *testing.T) {
		_, err := s.AuthenticateToken(context.Background(), "")
		assert.True(t, errors.Is(err, apperrs.ErrUnauthorized))
	})
	t.Run("unknown token is unauthorized", func(t *testing.T) {
		_, err := s.AuthenticateToken(context.Background(), "dat_bogus")
		assert.True(t, errors.Is(err, apperrs.ErrUnauthorized))
	})
	t.Run("revoked token is unauthorized", func(t *testing.T) {
		_, err := s.RevokeToken(context.Background(), "owner", created.ID)
		require.NoError(t, err)
		_, err = s.AuthenticateToken(context.Background(), token)
		assert.True(t, errors.Is(err, apperrs.ErrUnauthorized))
	})
}

func TestService_SetEnabled_DisconnectsLiveConnectionEitherWay(t *testing.T) {
	s := newTestService(newFakeRepo(), allowAll("owner"))
	created, _, err := s.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	conns := &fakeConnRegistry{}
	s.SetConnectionRegistry(conns)

	_, err = s.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	_, err = s.SetEnabled(t.Context(), "owner", created.ID, true)
	require.NoError(t, err)
	_, err = s.SetEnabled(t.Context(), "owner", created.ID, false)
	require.NoError(t, err)

	ids, _ := conns.calledWith()
	assert.Equal(t, []string{created.ID, created.ID}, ids, "each real switch drops the connection; a no-op does not")
}

func TestService_RevokeToken_AlreadyRevoked_DoesNotDisconnectAgain(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)

	conns := &fakeConnRegistry{}
	s.SetConnectionRegistry(conns)

	_, err = s.RevokeToken(context.Background(), "owner", created.ID)
	require.NoError(t, err)
	_, err = s.RevokeToken(context.Background(), "owner", created.ID)
	require.NoError(t, err)

	ids, _ := conns.calledWith()
	assert.Len(t, ids, 1)
}

func TestService_SyncFromCode_UnchangedAnnounceDoesNotTouchUpdatedAt(t *testing.T) {
	s := newTestService(newFakeRepo(), allowAll("owner"))
	created, _, err := s.Create(context.Background(), "owner", "ws-1", "x", []string{"tickets:read"})
	require.NoError(t, err)
	schema := json.RawMessage(`{"type":"object"}`)

	first := time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return first }
	a, err := s.SyncFromCode(context.Background(), created.ID, "Synced", "desc", []string{"ticket.created"}, schema)
	require.NoError(t, err)
	require.Equal(t, first, a.UpdatedAt)

	s.now = func() time.Time { return first.Add(time.Hour) }
	again, err := s.SyncFromCode(context.Background(), created.ID, " Synced ", "desc", []string{"ticket.created"}, nil)
	require.NoError(t, err)
	assert.Equal(t, first, again.UpdatedAt, "a reconnect announcing the same code is not a change")

	changed, err := s.SyncFromCode(context.Background(), created.ID, "Synced", "new desc", []string{"ticket.created"}, nil)
	require.NoError(t, err)
	assert.Equal(t, first.Add(time.Hour), changed.UpdatedAt)
}

func TestService_WorkspaceScope(t *testing.T) {
	perm := allowAll("owner")
	perm.members = map[string][]string{"owner": {"ws-1"}}
	repo := newFakeRepo()
	s := newTestService(repo, perm)
	ours, _, err := s.Create(context.Background(), "owner", "ws-1", "ours", []string{"tickets:read"})
	require.NoError(t, err)
	repo.rows["theirs"] = &Automation{ID: "theirs", WorkspaceID: "ws-2", Name: "theirs", Kind: KindDefault}

	t.Run("a workspace's list holds only its own automations", func(t *testing.T) {
		list, err := s.List(context.Background(), "owner", "ws-1")
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, ours.ID, list[0].ID)
	})
	t.Run("the list across workspaces leaves out one the caller is not in", func(t *testing.T) {
		list, err := s.List(context.Background(), "owner", "")
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, ours.ID, list[0].ID)
	})
	t.Run("switching another workspace's automation is not found, and leaves it alone", func(t *testing.T) {
		_, err := s.SetEnabled(context.Background(), "owner", "theirs", true)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		assert.False(t, repo.rows["theirs"].Enabled)
	})
	t.Run("creating in a workspace the caller is not in is not found", func(t *testing.T) {
		_, _, err := s.Create(context.Background(), "owner", "ws-2", "x", []string{"tickets:read"})
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestService_RevokeRotateAndDelete_DisconnectTheLiveConnection(t *testing.T) {
	tests := []struct {
		name   string
		act    func(s *Service, id string) error
		reason string
	}{
		{"revoking the token", func(s *Service, id string) error { _, err := s.RevokeToken(t.Context(), "owner", id); return err }, "token revoked"},
		{"minting a new token", func(s *Service, id string) error { _, _, err := s.MintToken(t.Context(), "owner", id); return err }, "token rotated"},
		{"deleting the automation", func(s *Service, id string) error { return s.Delete(t.Context(), "owner", id) }, "automation deleted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestService(newFakeRepo(), allowAll("owner"))
			created, _, err := s.Create(t.Context(), "owner", "ws-1", "x", []string{"tickets:read"})
			require.NoError(t, err)
			conns := &fakeConnRegistry{}
			s.SetConnectionRegistry(conns)

			require.NoError(t, tt.act(s, created.ID))

			ids, reasons := conns.calledWith()
			assert.Equal(t, []string{created.ID}, ids)
			assert.Equal(t, []string{tt.reason}, reasons)
		})
	}
}
