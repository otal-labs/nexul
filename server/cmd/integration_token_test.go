package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

// TestInstall_ComesWithItsTokenOrNotAtAll: the token is shown once, so an integration without one is of no use to anybody.
func TestInstall_ComesWithItsTokenOrNotAtAll(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	_, err := f.db.Exec(`CREATE TRIGGER stop BEFORE INSERT ON integration_tokens BEGIN SELECT RAISE(ABORT, 'stopped'); END`)
	require.NoError(t, err)
	_, _, _, err = f.svc.integrationsSvc.Install(identitytest.OwnDevice(signedIn(uOwner)), uOwner, "Relay", integrations.TrustCommunity, "", []integrations.Scope{"docs:read"})
	require.Error(t, err)
	listed, err := f.svc.integrationsSvc.ListInstalls(t.Context(), uOwner)
	require.NoError(t, err)
	assert.Empty(t, listed)
}
