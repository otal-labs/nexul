package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0246_GrantsNoRoleTheFindings upgrades a workspace with a role that changes repositories: it gains
// nothing, since a finding names files a person may not read on the git host, and only an Owner grants that right.
func TestMigration0246_GrantsNoRoleTheFindings(t *testing.T) {
	db := migrateBefore(t, "0246")
	_, err := db.Exec(`
INSERT INTO roles (id, workspace_id, name, is_owner_role, created_at, updated_at, permissions) VALUES
    ('role-dev', 'workspace-default', 'Dev', 0, 1, 1, '["repositories:read","repositories:write"]');`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db), "0246 and every later migration apply on top, as an upgrade would")

	var perms string
	require.NoError(t, db.QueryRow(`SELECT permissions FROM roles WHERE id = 'role-dev'`).Scan(&perms))
	assert.JSONEq(t, `["repositories:read","repositories:write"]`, perms)
	var scans int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM secret_scans`).Scan(&scans))
	assert.Zero(t, scans, "no repository is scanned until an Owner turns it on")
}
