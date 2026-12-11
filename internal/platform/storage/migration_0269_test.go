package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0269_PrivateTargetsStayReachableOnlyWhereARelayAlreadyPosts upgrades a database: an instance with a live
// integration webhook keeps posting to private and loopback receivers, since the relay reached any address before, and
// the switch says the upgrade set it, which keeps destinations public-only; one with none, or only a revoked one, and a
// fresh install refuse them until the Owner allows them. The Owner's own choice is no longer the upgrade's.
func TestMigration0269_PrivateTargetsStayReachableOnlyWhereARelayAlreadyPosts(t *testing.T) {
	install := `INSERT INTO integration_installs (id, name, trust_tier, webhook_url, webhook_secret, scopes, created_by, created_at, revoked_at)
		VALUES (?, 'acme', 'community', 'http://10.0.0.5/hook', 's', '[]', 'u-owner', 1, ?)`
	tests := []struct {
		name    string
		seed    func(t *testing.T, exec func(string, ...any))
		allowed bool
	}{
		{"no integration", func(*testing.T, func(string, ...any)) {}, false},
		{"a live integration webhook", func(_ *testing.T, exec func(string, ...any)) { exec(install, "i-1", nil) }, true},
		{"only a revoked one", func(_ *testing.T, exec func(string, ...any)) { exec(install, "i-1", 5) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := migrateBefore(t, "0269")
			tt.seed(t, func(q string, args ...any) {
				_, err := db.Exec(q, args...)
				require.NoError(t, err)
			})

			require.NoError(t, Migrate(db), "0269 applies on top, as an upgrade would")

			repo := New(db, testEncKey).PrivateNetwork
			on, byUpgrade, err := repo.PrivateTargets(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tt.allowed, on)
			assert.Equal(t, tt.allowed, byUpgrade)

			require.NoError(t, repo.SetPrivateTargets(t.Context(), true, "u-owner", time.Unix(5, 0)))
			on, byUpgrade, err = repo.PrivateTargets(t.Context())
			require.NoError(t, err)
			assert.True(t, on)
			assert.False(t, byUpgrade)
		})
	}

	fresh, _, err := New(newTestDB(t), testEncKey).PrivateNetwork.PrivateTargets(t.Context())
	require.NoError(t, err)
	assert.False(t, fresh, "a fresh install refuses private targets")
}
