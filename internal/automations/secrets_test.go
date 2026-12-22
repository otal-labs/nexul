package automations

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func newTestSecretsService(repo SecretsRepo, perm PermissionGate) *SecretsService {
	s := NewSecretsService(repo, perm)
	s.now = func() time.Time { return time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC) }
	return s
}

func TestSecretsService_Set(t *testing.T) {
	t.Run("a member who may only read can neither set nor delete", func(t *testing.T) {
		s := newTestSecretsService(newFakeSecretsRepo(), readOnly("alice"))
		require.ErrorIs(t, s.Set(context.Background(), "alice", "ws-1", "API_KEY", "shh"), apperrs.ErrForbidden)
		require.ErrorIs(t, s.Delete(context.Background(), "alice", "ws-1", "API_KEY"), apperrs.ErrForbidden)
	})

	t.Run("rejects a name that isn't a valid identifier", func(t *testing.T) {
		s := newTestSecretsService(newFakeSecretsRepo(), allowAll("owner"))
		for _, bad := range []string{"", "1LEADING_DIGIT", "has space", "has-dash", "has.dot"} {
			err := s.Set(context.Background(), "owner", "ws-1", bad, "value")
			require.ErrorIsf(t, err, apperrs.ErrInvalid, "name %q", bad)
		}
	})

	t.Run("rejects an empty value", func(t *testing.T) {
		s := newTestSecretsService(newFakeSecretsRepo(), allowAll("owner"))
		err := s.Set(context.Background(), "owner", "ws-1", "API_KEY", "")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})

	t.Run("rejects a malformed secret reference without echoing it", func(t *testing.T) {
		s := newTestSecretsService(newFakeSecretsRepo(), allowAll("owner"))
		err := s.Set(context.Background(), "owner", "ws-1", "API_KEY", "op://vaultonly")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.Contains(t, err.Error(), "API_KEY")
		assert.NotContains(t, err.Error(), "vaultonly")
	})

	t.Run("set replaces an existing value wholesale", func(t *testing.T) {
		s := newTestSecretsService(newFakeSecretsRepo(), allowAll("owner"))
		require.NoError(t, s.Set(context.Background(), "owner", "ws-1", "API_KEY", "old"))
		require.NoError(t, s.Set(context.Background(), "owner", "ws-1", "API_KEY", "new"))

		all, err := s.AllSecrets(context.Background(), "ws-1")
		require.NoError(t, err)
		assert.Equal(t, "new", all["API_KEY"])
		list, err := s.List(context.Background(), "owner", "ws-1")
		require.NoError(t, err)
		assert.Len(t, list, 1, "replace, not append")
	})
}

func TestSecretsService_Secrets(t *testing.T) {
	t.Run("Secrets is not permission-gated (internal delivery-layer seam)", func(t *testing.T) {
		repo := newFakeSecretsRepo()
		require.NoError(t, repo.Set(context.Background(), "ws-1", "API_KEY", "sk-123", time.Now()))
		s := newTestSecretsService(repo, newFakePerm(nil))
		all, err := s.AllSecrets(context.Background(), "ws-1")
		require.NoError(t, err)
		assert.Equal(t, "sk-123", all["API_KEY"])
	})

	t.Run("a repo failure is wrapped, not swallowed", func(t *testing.T) {
		repo := newErroringSecretsRepo()
		repo.allErr = errBoom
		s := newTestSecretsService(repo, newFakePerm(nil))
		_, err := s.AllSecrets(context.Background(), "ws-1")
		require.ErrorIs(t, err, errBoom)
	})
}

func TestSecretsService_RepoFailures(t *testing.T) {
	t.Run("Set wraps a repo failure", func(t *testing.T) {
		repo := newErroringSecretsRepo()
		repo.setErr = errBoom
		s := newTestSecretsService(repo, allowAll("owner"))
		err := s.Set(context.Background(), "owner", "ws-1", "API_KEY", "value")
		require.ErrorIs(t, err, errBoom)
	})

	t.Run("Delete wraps a repo failure", func(t *testing.T) {
		repo := newErroringSecretsRepo()
		repo.deleteErr = errBoom
		s := newTestSecretsService(repo, allowAll("owner"))
		err := s.Delete(context.Background(), "owner", "ws-1", "API_KEY")
		require.ErrorIs(t, err, errBoom)
	})

	t.Run("Delete rejects a blank name", func(t *testing.T) {
		s := newTestSecretsService(newFakeSecretsRepo(), allowAll("owner"))
		err := s.Delete(context.Background(), "owner", "ws-1", "   ")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})

	t.Run("List wraps a repo failure", func(t *testing.T) {
		repo := newErroringSecretsRepo()
		repo.listErr = errBoom
		s := newTestSecretsService(repo, allowAll("owner"))
		_, err := s.List(context.Background(), "owner", "ws-1")
		require.ErrorIs(t, err, errBoom)
	})
}
