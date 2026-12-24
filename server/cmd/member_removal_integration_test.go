package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// TestRemoveMember_ComingBackStartsFromNothing: someone removed from a workspace and added again holds what their new role
// gives, not the rules that named them before, the private channels they were in or the access they gave a stack. What names them elsewhere stays.
func TestRemoveMember_ComingBackStartsFromNothing(t *testing.T) {
	parallel(t)
	f := newArchiveFixture(t)
	private, err := f.svc.chatSvc.CreatePrivateChannel(as(uOwner), wsDefault, uOwner, "salaries", chat.KindChannel, []string{uReader})
	require.NoError(t, err)
	dm, err := f.svc.chatSvc.CreateDM(as(uOwner), wsDefault, uOwner, []string{uReader})
	require.NoError(t, err)
	seedRow(t, f.db, "doc_folders", map[string]any{"id": "folder-plans", "project_id": pGeneral, "name": "Plans"})
	seedRow(t, f.db, "stacks", map[string]any{"id": "stack-shop", "project_id": pGeneral, "name": "storefront", "slug": "storefront", "machine": "m1"})
	seedRow(t, f.db, "plays", map[string]any{"id": "play-own", "workspace_id": wsDefault, "label": "Fix"})
	seedRow(t, f.db, "machines", map[string]any{"id": machineM1, "name": "m1"})
	rule := func(resource, id string) {
		seedRow(t, f.db, "permission_overwrites", map[string]any{"resource_type": resource, "resource_id": id, "target": "person", "user_id": uReader, "allow": `["docs:read"]`, "deny": `[]`})
	}
	for resource, id := range map[string]string{"folder": "folder-plans", "doc": "doc-general", "stack": "stack-shop", "play": "play-own", "channel": f.channel.ID, "machine": machineM1} {
		rule(resource, id)
	}
	rule("doc", "doc-acme")
	for stack, giver := range map[string]string{"stack-shop": uReader, "stack-blog": uOwner} {
		if stack != "stack-shop" {
			seedRow(t, f.db, "stacks", map[string]any{"id": stack, "project_id": pGeneral, "name": stack, "slug": stack, "machine": "m1"})
		}
		seedRow(t, f.db, "stack_credentials", map[string]any{"stack_id": stack, "project_id": pGeneral, "granted_by": giver, "rights": `["tickets:read"]`})
	}

	require.NoError(t, f.svc.tenancySvc.RemoveMember(as(uOwner), uOwner, wsDefault, uReader))
	require.NoError(t, f.store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: uReader, WorkspaceID: wsDefault, RoleID: "role-plain", CreatedAt: time.Now()}))

	_, err = f.svc.chatSvc.ListMessages(as(uReader), private.ID, uReader, 10)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the private channel they were in")
	_, err = f.svc.chatSvc.ListMessages(as(uReader), dm.ID, uReader, 10)
	require.NoError(t, err, "a direct message is still between the two")
	rows, err := f.db.Query(`SELECT resource_type || ' ' || resource_id FROM permission_overwrites WHERE user_id = ? AND resource_type != 'project' ORDER BY 1`, uReader)
	require.NoError(t, err)
	defer rows.Close() //nolint:errcheck // a close error says nothing about what the test checks
	var left []string
	for rows.Next() {
		var r string
		require.NoError(t, rows.Scan(&r))
		left = append(left, r)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"doc doc-acme", "machine " + machineM1}, left, "another workspace's rule and a machine's stay")
	var gives string
	require.NoError(t, f.db.QueryRow(`SELECT group_concat(stack_id) FROM stack_credentials`).Scan(&gives))
	assert.Equal(t, "stack-blog", gives, "the access they gave a stack ended, the Owner's did not")
}
