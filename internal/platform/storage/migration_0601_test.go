package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
)

// TestMigration0601_MarksEveryTokenMadeBeforeAndGivesNoneAPermission: the mark is all a stored token gains, whatever its
// row looks like, and what holds no scope opens nothing before or after.
func TestMigration0601_MarksEveryTokenMadeBeforeAndGivesNoneAPermission(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0601")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-1', 'alice', 1, 1);
INSERT INTO integration_installs (id, name, trust_tier, webhook_url, webhook_secret, scopes, created_by, created_at, revoked_at) VALUES
    ('chat', 'Bot', 'community', '', 's', '["chat:write","chat:read","chat:read"]', 'u-1', 1, NULL),
    ('gone', 'Old', 'verified', '', 's', '["pages:write"]', 'u-1', 1, 2),
    ('empty', 'None', 'community', '', 's', '[]', 'u-1', 1, NULL),
    ('blank', 'Blank', 'community', '', 's', '', 'u-1', 1, NULL),
    ('broken', 'Broken', 'community', '', 's', '["chat:write"', 'u-1', 1, NULL);
INSERT INTO automations (id, workspace_id, name, kind, scopes, token_hash, created_by, created_at, updated_at) VALUES
    ('blob', 'workspace-default', 'Blob', 'custom', CAST('["workspaces:write"]' AS BLOB), 'h1', 'u-1', 1, 1),
    ('text', 'workspace-default', 'Text', 'custom', '["dns:write"]', 'h2', 'u-1', 1, 1),
    ('blank', 'workspace-default', 'Blank', 'custom', x'', 'h3', 'u-1', 1, 1),
    ('shipped', 'workspace-default', 'Shipped', 'default', CAST('["tickets:write"]' AS BLOB), 'h4', '', 1, 1);`)
	require.NoError(t, err)
	column := func(table string) []string {
		return upgradeColumn(t, db, `SELECT id || ' ' || CAST(scopes AS TEXT) FROM `+table+` ORDER BY id`)
	}

	require.NoError(t, Migrate(db))
	installs, automations := []string{
		`blank `, `broken ["chat:write"`, `chat ["chat:write","chat:read","chat:read","` + identity.ScopesAsBefore + `"]`, `empty []`, `gone ["pages:write","` + identity.ScopesAsBefore + `"]`,
	}, []string{
		`blank `, `blob ["workspaces:write","` + identity.ScopesAsBefore + `"]`, `shipped ["tickets:write"]`, `text ["dns:write","` + identity.ScopesAsBefore + `"]`,
	}
	assert.Equal(t, installs, column("integration_installs"))
	assert.Equal(t, automations, column("automations"))
	assert.Equal(t, []string{"workspaces:write", identity.ScopesAsBefore}, storedAutomationScopes(t, db, "blob"), "it still reads as the BLOB the repo wrote")
}
