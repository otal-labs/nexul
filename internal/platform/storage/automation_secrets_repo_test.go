package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAutomationSecretsRepo_SetAndAll(t *testing.T) {
	s := newTestStore(t)
	now := time.Now().UTC()
	require.NoError(t, s.AutomationSecrets.Set(context.Background(), "workspace-default", "API_KEY", "sk-123", now))

	all, err := s.AutomationSecrets.All(context.Background(), "workspace-default")
	require.NoError(t, err)
	assert.Equal(t, "sk-123", all["API_KEY"])
}

func TestAutomationSecretsRepo_ValueIsEncryptedAtRest(t *testing.T) {
	s := newTestStore(t)
	require.NoError(t, s.AutomationSecrets.Set(context.Background(), "workspace-default", "API_KEY", "sk-123-plaintext-marker", time.Now().UTC()))

	var stored string
	require.NoError(t, s.db.QueryRow(`SELECT value FROM automation_secrets WHERE name = ?`, "API_KEY").Scan(&stored))
	assert.NotContains(t, stored, "sk-123-plaintext-marker", "the raw column must hold ciphertext, never the plaintext value")
}

func TestAutomationSecretsRepo_SetReplacesWholesalePreservingCreatedAt(t *testing.T) {
	s := newTestStore(t)
	created := time.Unix(1000, 0).UTC()
	require.NoError(t, s.AutomationSecrets.Set(context.Background(), "workspace-default", "API_KEY", "old", created))
	updated := time.Unix(2000, 0).UTC()
	require.NoError(t, s.AutomationSecrets.Set(context.Background(), "workspace-default", "API_KEY", "new", updated))

	all, err := s.AutomationSecrets.All(context.Background(), "workspace-default")
	require.NoError(t, err)
	assert.Equal(t, "new", all["API_KEY"])

	list, err := s.AutomationSecrets.List(context.Background(), "workspace-default")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.True(t, list[0].CreatedAt.Equal(created), "created_at survives a replace")
	assert.True(t, list[0].UpdatedAt.Equal(updated))
}

func TestAutomationSecretsRepo_List_NeverExposesValue(t *testing.T) {
	s := newTestStore(t)
	require.NoError(t, s.AutomationSecrets.Set(context.Background(), "workspace-default", "API_KEY", "sk-123", time.Now().UTC()))

	list, err := s.AutomationSecrets.List(context.Background(), "workspace-default")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "API_KEY", list[0].Name)
	// SecretMeta has no value field to leak — this is a shape guarantee,
	// not a runtime check.
}

func TestAutomationSecretsRepo_Delete(t *testing.T) {
	s := newTestStore(t)
	require.NoError(t, s.AutomationSecrets.Set(context.Background(), "workspace-default", "API_KEY", "sk-123", time.Now().UTC()))
	require.NoError(t, s.AutomationSecrets.Delete(context.Background(), "workspace-default", "API_KEY"))

	all, err := s.AutomationSecrets.All(context.Background(), "workspace-default")
	require.NoError(t, err)
	assert.Empty(t, all)
}

func TestAutomationSecretsRepo_DeleteUnknownName_NoOp(t *testing.T) {
	s := newTestStore(t)
	require.NoError(t, s.AutomationSecrets.Delete(context.Background(), "workspace-default", "NEVER_SET"))
}

func TestAutomationSecretsRepo_PoolIsPerWorkspace(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.AutomationSecrets.Set(ctx, "ws-a", "API_KEY", "for-a", time.Now().UTC()))
	require.NoError(t, s.AutomationSecrets.Set(ctx, "ws-b", "API_KEY", "for-b", time.Now().UTC()))
	require.NoError(t, s.AutomationSecrets.Delete(ctx, "ws-b", "API_KEY"))

	a, err := s.AutomationSecrets.All(ctx, "ws-a")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"API_KEY": "for-a"}, a, "the same name in another workspace is its own secret")
	b, err := s.AutomationSecrets.List(ctx, "ws-b")
	require.NoError(t, err)
	assert.Empty(t, b)
}

func TestAutomationSecretsRepo_ASecretSealedUnderAnotherAuthSecret_IsNamedAndKeepsTheOthersBack(t *testing.T) {
	s := newTestStore(t)
	require.NoError(t, otherKeyStore(s).AutomationSecrets.Set(t.Context(), "workspace-default", "OLD_KEY", "sk-1", time.Now().UTC()))
	require.NoError(t, s.AutomationSecrets.Set(t.Context(), "workspace-default", "API_KEY", "sk-2", time.Now().UTC()))
	marked := func() map[string]bool {
		list, err := s.AutomationSecrets.List(t.Context(), "workspace-default")
		require.NoError(t, err)
		out := map[string]bool{}
		for _, m := range list {
			out[m.Name] = m.Lost
		}
		return out
	}

	assert.Equal(t, map[string]bool{"API_KEY": false, "OLD_KEY": true}, marked())
	_, err := s.AutomationSecrets.All(t.Context(), "workspace-default")
	require.ErrorContains(t, err, "OLD_KEY", "a run without it would settle its event for good")

	require.NoError(t, s.AutomationSecrets.Set(t.Context(), "workspace-default", "OLD_KEY", "sk-3", time.Now().UTC()))
	assert.Equal(t, map[string]bool{"API_KEY": false, "OLD_KEY": false}, marked())
	all, err := s.AutomationSecrets.All(t.Context(), "workspace-default")
	require.NoError(t, err)
	assert.Len(t, all, 2)
}
