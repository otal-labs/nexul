package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0542_DeletesWhatNamesAFormerMember: alice is in every workspace, bob is in Acme alone, carol is in none,
// with an invitation waiting. Each has a rule on one of everything and a seat in every conversation.
func TestMigration0542_DeletesWhatNamesAFormerMember(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0542")
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1), ('bob', 'bob', 1, 1), ('carol', 'carol', 1, 1);
INSERT INTO workspaces (id, name, slug, created_at, updated_at, archived_at) VALUES ('acme', 'Acme', 'acme', 1, 1, NULL), ('shut', 'Shut', 'shut', 1, 1, 5);
INSERT INTO workspace_members (user_id, workspace_id, created_at) VALUES
    ('alice', 'workspace-default', 1), ('alice', 'acme', 1), ('alice', 'shut', 1), ('bob', 'acme', 1);
INSERT INTO roles (id, workspace_id, name, created_at, updated_at) VALUES ('role-dev', 'workspace-default', 'Dev', 1, 1);
INSERT INTO workspace_invites (workspace_id, login, role_id, invited_by, created_at) VALUES ('workspace-default', 'carol', 'role-dev', 'alice', 1);
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES
    ('project-home', 'Home', 'HOME', 0, 'workspace-default', 1, 1), ('project-acme', 'Shop', 'SHOP', 0, 'acme', 1, 1), ('project-shut', 'Old', 'OLD', 0, 'shut', 1, 1);
INSERT INTO doc_folders (id, project_id, name, created_at, updated_at) VALUES ('folder-home', 'project-home', 'Plans', 1, 1);
INSERT INTO docs (id, project_id, title, body, deleted_at, created_at, updated_at) VALUES
    ('doc-home', 'project-home', 'Plan', '', NULL, 1, 1), ('doc-deleted', 'project-home', 'Old plan', '', 5, 1, 1), ('doc-acme', 'project-acme', 'Shop plan', '', NULL, 1, 1);
INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES
    ('stack-home', 'project-home', 'web', 'web', 'm1', 'run', 1, 1), ('stack-instance', NULL, 'proxy', 'proxy', 'm1', 'run', 1, 1);
INSERT INTO plays (id, workspace_id, label, type, created_at, updated_at) VALUES ('play-home', 'workspace-default', 'Mine', 'ticket', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, private, created_by, created_at, updated_at) VALUES
    ('home-public', 'workspace-default', 'channel', 'eng', 0, 'alice', 1, 1), ('home-private', 'workspace-default', 'channel', 'salaries', 1, 'bob', 1, 1),
    ('home-voice', 'workspace-default', 'voice_channel', 'standup', 1, 'alice', 1, 1), ('home-dm', 'workspace-default', 'dm', '', 0, 'alice', 1, 1),
    ('acme-private', 'acme', 'channel', 'board', 1, 'alice', 1, 1), ('shut-private', 'shut', 'channel', 'board', 1, 'alice', 1, 1);
INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES ('m-1', 'home-private', 'bob', 'Hello.', 1, 1);
INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, created_at, updated_at)
SELECT r.type, r.id, 'person', u.id, '["docs:read"]', 1, 1 FROM users u JOIN (
    SELECT 'project' AS type, id FROM projects WHERE id LIKE 'project-%' AND name IN ('Home', 'Shop', 'Old') UNION ALL SELECT 'folder', 'folder-home'
    UNION ALL SELECT 'doc', id FROM docs UNION ALL SELECT 'stack', id FROM stacks UNION ALL SELECT 'play', 'play-home' UNION ALL SELECT 'channel', 'home-public'
    UNION ALL SELECT 'machine', 'm1' UNION ALL SELECT 'instance_area', 'runners' UNION ALL SELECT 'computer', 'c1') r
WHERE u.id IN ('alice', 'bob', 'carol');
INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, created_at, updated_at) VALUES ('doc', 'doc-home', 'role', 'role-dev', 1, 1);
INSERT INTO conversation_participants (conversation_id, user_id, created_at)
SELECT c.id, u.id, 1 FROM conversations c, users u WHERE c.name <> 'general' AND u.id IN ('alice', 'bob', 'carol');`)
	require.NoError(t, err)
	named := func(user string) []string {
		return upgradeColumn(t, db, `SELECT resource_id FROM permission_overwrites WHERE user_id = '`+user+`' UNION ALL
SELECT conversation_id FROM conversation_participants WHERE user_id = '`+user+`' ORDER BY 1`)
	}
	everything := named("alice")
	require.Len(t, everything, 20)
	others := `SELECT (SELECT COUNT(*) FROM messages) || ' ' || (SELECT COUNT(*) FROM workspace_invites) || ' ' || (SELECT COUNT(*) FROM permission_overwrites WHERE target = 'role')`
	before := upgradeColumn(t, db, others)

	require.NoError(t, Migrate(db))

	// What no workspace holds stays whoever it names, and so do a direct message and the seat a public channel never reads.
	stays := []string{"c1", "home-dm", "home-public", "m1", "runners", "stack-instance"}
	assert.Equal(t, everything, named("alice"), "a member keeps everything, also in an archived workspace")
	assert.Equal(t, slices.Sorted(slices.Values(append([]string{"acme-private", "doc-acme", "project-acme"}, stays...))), named("bob"), "in one workspace and out of the others")
	assert.Equal(t, stays, named("carol"), "invited, not a member yet")
	assert.Equal(t, before, upgradeColumn(t, db, others), "messages, the invitation and a role's rule")

	bob, carol := named("bob"), named("carol")
	script, err := migrationFS.ReadFile("migrations/0542_former_members_rules.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(script))
	require.NoError(t, err)
	assert.Equal(t, [][]string{everything, bob, carol}, [][]string{named("alice"), named("bob"), named("carol")}, "a second run finds nothing")
}
