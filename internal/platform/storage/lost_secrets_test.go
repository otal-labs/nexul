package storage

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/searchindex"
)

// After a restore onto a machine without the old auth-secret file every page must open, with the secret to enter again
// and nothing running that would need it.
func TestASettingSealedUnderAnotherAuthSecret_ReadsAsNotEntered_AndOpensAgainWithTheOldOne(t *testing.T) {
	t.Parallel()
	ctx, at := t.Context(), time.Unix(1000, 0).UTC()
	s := newTestStore(t)
	other := otherKeyStore(s)

	_, err := s.Settings.SetProviderOAuth(ctx, auth.ProviderGoogle, "acme-client", "acme-google-secret")
	require.NoError(t, err)
	signIn, err := other.Settings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "acme-client", signIn.GoogleOAuthClientID)
	assert.False(t, signIn.ProviderConfigured(auth.ProviderGoogle))

	require.NoError(t, s.AuditSettings.Set(ctx, auditlog.Settings{RetentionDays: 400, StreamURL: "https://logs.example.com", StreamSecret: "acme-stream-secret", StreamEnabled: true, UpdatedAt: at}))
	audit, err := other.AuditSettings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, auditlog.Settings{RetentionDays: 400, StreamURL: "https://logs.example.com", SecretLost: true, UpdatedAt: at}, audit, "nothing is sent signed with no secret")

	inbound := email.Inbound{Enabled: true, Address: "in@example.com", Secret: "acme-inbound-secret", Replies: true}
	require.NoError(t, s.Email.SetInbound(ctx, inbound, "alice", at))
	in, err := other.Email.Inbound(ctx)
	require.NoError(t, err)
	assert.Equal(t, email.Inbound{Address: "in@example.com", SecretLost: true}, in, "on, it would take mail signed with an empty secret")

	require.NoError(t, s.SSO.Set(ctx, sso.Settings{IssuerURL: "https://idp.example.com", ClientID: "acme", ClientSecret: "acme-sso-secret", DisplayName: "Acme", JoinRoleID: "role-1", UpdatedAt: at}))
	oidc, err := other.SSO.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "https://idp.example.com", oidc.IssuerURL)
	assert.False(t, oidc.Configured())

	require.NoError(t, s.SSO.SetSAML(ctx, sso.SAMLSettings{
		IdP: sso.IdPMetadata{EntityID: "acme-idp", SSOURL: "https://idp.example.com/sso", Certificates: []string{"cert"}}, EmailAttribute: "email", DisplayName: "Acme",
		JoinRoleID: "role-1", SPKey: "acme-sp-key", SPCertificate: "sp-cert", UpdatedAt: at,
	}))
	saml, err := other.SSO.GetSAML(ctx)
	require.NoError(t, err)
	assert.True(t, saml.Saved())
	assert.False(t, saml.Configured())

	// As turning SSO-only off without a license does, the way back in after a restore.
	require.NoError(t, other.SSO.Set(ctx, oidc))
	require.NoError(t, other.SSO.SetSAML(ctx, saml))
	oidc, err = s.SSO.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "acme-sso-secret", oidc.ClientSecret, "it opens again once the old auth-secret file is back")
	saml, err = s.SSO.GetSAML(ctx)
	require.NoError(t, err)
	assert.Equal(t, "acme-sp-key", saml.SPKey)

	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(ctx, connectors.AppConfig{ConnectorID: "github", ClientID: "acme-app", ClientSecret: "acme-app-secret"}))
	require.NoError(t, s.ConnectorAppConfig.SetPrivateKey(ctx, "github", "acme-private-key"))
	app, err := other.ConnectorAppConfig.GetAppConfig(ctx, "github")
	require.NoError(t, err)
	assert.Equal(t, connectors.AppConfig{ConnectorID: "github", ClientID: "acme-app"}, app)

	require.NoError(t, s.Connectors.SaveCredentials(ctx, connectors.Credentials{ConnectorID: "github", AccessToken: "acme-access-token", ConnectedBy: "alice", ConnectedAt: at}))
	_, err = other.Connectors.GetCredentials(ctx, "github")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, err, crypto.ErrDecrypt, "whoever counts the lost ones tells it from one never connected")

	seedChatUser(t, s, "alice")
	require.NoError(t, s.GitHubUserLinks.SaveGitHubLink(ctx, auth.GitHubLink{UserID: "alice", AccessToken: "acme-user-token", ConnectedAt: at}))
	_, err = other.GitHubUserLinks.GetGitHubLink(ctx, "alice")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	back, err := s.Email.Inbound(ctx)
	require.NoError(t, err)
	assert.Equal(t, inbound, back, "reading it with another secret takes nothing away")

	audit.RetentionDays = 500
	require.NoError(t, other.AuditSettings.Set(ctx, audit))
	kept, err := s.AuditSettings.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, auditlog.Settings{RetentionDays: 500, StreamURL: "https://logs.example.com", StreamSecret: "acme-stream-secret", StreamEnabled: true, UpdatedAt: at}, kept,
		"nor does saving something else")
	in.Address = "mail@example.com"
	require.NoError(t, other.Email.SetInbound(ctx, in, "alice", at))
	back, err = s.Email.Inbound(ctx)
	require.NoError(t, err)
	inbound.Address = "mail@example.com"
	assert.Equal(t, inbound, back)

	bucket := backups.Settings{InstanceID: "i-1", Enabled: true, Endpoint: "https://s3.example.com", Bucket: "acme", AccessKeyID: "AKIAEXAMPLE", SecretAccessKey: "acme-bucket-secret", Keep: 7, UpdatedAt: at}
	require.NoError(t, s.Backups.SetSettings(ctx, bucket))
	copies, err := other.Backups.Settings(ctx)
	require.NoError(t, err)
	copies.Keep = 30
	require.NoError(t, other.Backups.SetSettings(ctx, copies))
	bucket.Keep = 30
	stored, err := s.Backups.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, bucket, stored, "nor does changing how many backups are kept")
	copies.SecretAccessKey = "entered-again"
	require.NoError(t, other.Backups.SetSettings(ctx, copies))
	copies.SecretLost = false
	stored, err = other.Backups.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, copies, stored, "one entered again takes its place, with the switch as saved")

	in.Secret, in.SecretLost = "", false // as the form clears it
	require.NoError(t, other.Email.SetInbound(ctx, in, "alice", at))
	back, err = s.Email.Inbound(ctx)
	require.NoError(t, err)
	assert.Empty(t, back.Secret)
}

// The log is where an operator learns after a restore that something has to be entered again, and a loop reads the same
// secret every minute.
func TestALostSecret_IsWarnedOfOnceAStartWithoutItsValue(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	ctx := logging.CtxWithLogger(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)))
	s := newTestStore(t)
	require.NoError(t, s.AutomationSecrets.Set(ctx, "ws-a", "API_KEY", "for-a", time.Now().UTC()))
	require.NoError(t, s.AutomationSecrets.Set(ctx, "ws-b", "API_KEY", "for-b", time.Now().UTC()))
	require.NoError(t, s.SearchIndex.Save(ctx, searchindex.Settings{Settings: modelservice.Settings{URL: "https://models.example.com", Key: "sk-acme"}, UpdatedAt: time.Now().UTC()}, false))
	other := otherKeyStore(s)
	for range 3 {
		for _, ws := range []string{"ws-a", "ws-b"} {
			_, err := other.AutomationSecrets.List(ctx, ws)
			require.NoError(t, err)
		}
		_, err := other.SearchIndex.Settings(ctx)
		require.NoError(t, err)
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	require.Len(t, lines, 3, "one for each secret, the two of one name too")
	assert.Contains(t, lines[0], "automation secret API_KEY")
	assert.Contains(t, lines[2], "the search address's key")
	for _, line := range lines {
		assert.Contains(t, line, "level=WARN")
		assert.NotRegexp(t, "for-a|for-b|sk-acme", line)
	}
}
