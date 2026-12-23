package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/roles"
)

// TestOnCall_ALostRotationReachesAnInbox: whoever set it hears once, and an Owner of the instance when that person is gone too.
func TestOnCall_ALostRotationReachesAnInbox(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		setBy string
		lose  func(*testing.T, socketCast)
		want  string
	}{
		"the last holder's account is disabled": {"u-bob", func(t *testing.T, c socketCast) {
			require.NoError(t, c.svc.authSvc.DisableAccount(as("u-bob"), "u-bob", "u-carol"))
		}, "Nobody is on call for Storefront any more: no one with the role Ops can open its stacks"},
		"the last holder left, who had set it": {"u-carol", func(t *testing.T, c socketCast) {
			require.NoError(t, c.svc.tenancySvc.RemoveMember(as("u-bob"), "u-bob", wsDefault, "u-carol"))
		}, "Nobody is on call for Storefront any more: no one with the role Ops can open its stacks"},
		"the role is deleted": {"u-bob", func(t *testing.T, c socketCast) {
			require.NoError(t, c.svc.rolesSvc.Delete(as("u-bob"), wsDefault, "role-ops", "u-bob"))
		}, "Nobody is on call for Storefront any more: the role was deleted"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, now := newSocketCast(t), time.Now()
			require.NoError(t, c.store.Roles.Create(t.Context(), &roles.Role{ID: "role-ops", WorkspaceID: wsDefault, Name: "Ops", Permissions: grant("stacks:read"), CreatedAt: now, UpdatedAt: now}))
			_, err := c.db.ExecContext(t.Context(), `INSERT INTO member_roles (user_id, workspace_id, role_id, created_at) VALUES ('u-carol', ?, 'role-ops', 1)`, wsDefault)
			require.NoError(t, err)
			set, err := c.svc.deploySvc.SetOnCallRole(identitytest.OwnDevice(signedIn(tt.setBy)), c.project, "role-ops")
			require.NoError(t, err)
			require.NotEmpty(t, set.OnNow)

			tt.lose(t, c)
			var user, title string
			require.Eventually(t, func() bool {
				return c.db.QueryRowContext(t.Context(), `SELECT user_id, subject_title FROM notifications WHERE kind = ? AND subject_title LIKE 'Nobody%'`, deploy.TopicOnCallAssigned).Scan(&user, &title) == nil
			}, loopWait, 20*time.Millisecond)
			assert.Equal(t, "u-bob", user)
			assert.Equal(t, tt.want, title)
		})
	}
}
