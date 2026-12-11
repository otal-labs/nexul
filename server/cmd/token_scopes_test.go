package main

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
)

// TestScopedTokens_MintNothingWiderThanThemselves: an automation or integration token that may create automations or
// integrations hands out none holding a scope it lacks, nor a fresh token for a sibling that holds one; within its
// own scopes it still may.
func TestScopedTokens_MintNothingWiderThanThemselves(t *testing.T) {
	t.Parallel()
	c := newConsentCast(t)
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: uOwner, Session: true})
	parent, automation, err := c.f.svc.automationsSvc.Create(ctx, uOwner, wsDefault, "parent", []string{"automations:write", "integrations:write", "tickets:read"})
	require.NoError(t, err)
	_, err = c.f.svc.automationsSvc.SetEnabled(ctx, uOwner, parent.ID, true)
	require.NoError(t, err)
	sibling, _, err := c.f.svc.automationsSvc.Create(ctx, uOwner, wsDefault, "sibling", []string{"accounts:write"})
	require.NoError(t, err)
	integration, _, _, err := c.f.svc.integrationsSvc.Install(identitytest.OwnDevice(ctx), uOwner, "parent", integrations.TrustVerified, "",
		[]integrations.Scope{"automations:write", "integrations:write", "tickets:read"})
	require.NoError(t, err)

	for name, token := range map[string]string{"automation": automation, "integration": integration} {
		wider := c.doWith(t, token, http.MethodPost, "/api/automations", `{"workspace_id":"`+wsDefault+`","name":"child","scopes":["accounts:write"]}`)
		assert.Equal(t, http.StatusForbidden, wider.Code, "%s token created an automation wider than itself: %s", name, wider.Body.String())
		rotated := c.doWith(t, token, http.MethodPost, "/api/automations/"+sibling.ID+"/token", "")
		assert.Equal(t, http.StatusForbidden, rotated.Code, "%s token minted a token for an automation wider than itself: %s", name, rotated.Body.String())
		install := c.doWith(t, token, http.MethodPost, "/api/integrations", `{"name":"child","trust_tier":"verified","scopes":["accounts:write"]}`)
		assert.Equal(t, http.StatusForbidden, install.Code, "%s token installed an integration wider than itself: %s", name, install.Body.String())
		within := c.doWith(t, token, http.MethodPost, "/api/automations", `{"workspace_id":"`+wsDefault+`","name":"child `+name+`","scopes":["tickets:read"]}`)
		assert.Equal(t, http.StatusCreated, within.Code, "%s token: %s", name, within.Body.String())
	}
	session := c.doWith(t, c.sessions[uOwner], http.MethodPost, "/api/automations", `{"workspace_id":"`+wsDefault+`","name":"owner's","scopes":["accounts:write","automations:write"]}`)
	assert.Equal(t, http.StatusCreated, session.Code, "the Owner's own session creates any scope: %s", session.Body.String())
	install := c.doWith(t, c.sessions[uOwner], http.MethodPost, "/api/integrations", `{"name":"owner's","trust_tier":"verified","scopes":["accounts:write"]}`)
	assert.Equal(t, http.StatusCreated, install.Code, "the Owner's own session installs any scope: %s", install.Body.String())
	rotated := c.doWith(t, c.sessions[uOwner], http.MethodPost, "/api/automations/"+sibling.ID+"/token", "")
	assert.Equal(t, http.StatusCreated, rotated.Code, "the Owner's own session re-mints any token: %s", rotated.Body.String())
}
