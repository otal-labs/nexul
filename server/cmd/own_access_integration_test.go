package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TestMyAccess_ListsAnInstanceActionOnlyToWhoHoldsIt: the Owner of another workspace than the instance's own holds
// everything in it, and no action of the instance, so the list they and their agents read never offers one the server
// refuses. The instance Owner's lists all of them in either workspace.
func TestMyAccess_ListsAnInstanceActionOnlyToWhoHoldsIt(t *testing.T) {
	parallel(t)
	f := newArchiveFixture(t)
	listed := func(user, workspaceID string) (instance, workspace []string) {
		t.Helper()
		me, err := f.svc.tenancySvc.MyAccess(as(user), workspaceID, user)
		require.NoError(t, err)
		for _, a := range me.Permissions {
			if permissions.AreaOf(permissions.Action(a)) != permissions.AreaInstance {
				workspace = append(workspace, a)
				continue
			}
			instance = append(instance, a)
		}
		return instance, workspace
	}

	all, own := listed(uOwner, f.acme.ID)
	require.Contains(t, all, string(permissions.DNSRead))
	home, _ := listed(uOwner, wsDefault)
	assert.ElementsMatch(t, home, all)

	clerks, clerksOwn := listed(uClerk, f.acme.ID)
	assert.ElementsMatch(t, own, clerksOwn, "as its Owner they hold all the workspace has")
	for _, a := range all {
		action := permissions.Action(a)
		held := f.svc.accessSvc.RequireArea(as(uClerk), permissions.InstanceAreaOf(action), action) == nil
		if permissions.InstanceAreaOf(action) != "" {
			assert.Equal(t, held, slices.Contains(clerks, a), a)
		}
	}
	assert.NotContains(t, clerks, string(permissions.DNSRead))
	assert.Contains(t, clerks, string(permissions.AccountsRead), "their role in the instance's own workspace gives them this one")
}
