package storage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestConnectorAppConfigRepo_GetAppConfig_NeverSet proves a connector whose
// app config has never been set returns a clean not-configured state (zero
// AppConfig, Configured() == false), not an error — this is a settings knob,
// not a connection with a missing-vs-present error distinction.
func TestConnectorAppConfigRepo_GetAppConfig_NeverSet(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	got, err := s.ConnectorAppConfig.GetAppConfig(ctx, "github")
	require.NoError(t, err)
	assert.Equal(t, "github", got.ConnectorID)
	assert.False(t, got.Configured())
	assert.Equal(t, "", got.ClientID)
	assert.Equal(t, "", got.ClientSecret)
}

// TestConnectorAppConfigRepo_SetGet_RoundTrip proves the app config
// round-trips through storage and that the client secret is genuinely
// encrypted at rest (raw-column ciphertext assertion, same convention as
// auth_repo_test.go's TestSettingsRepo_SetProviderOAuth_RoundTrip).
func TestConnectorAppConfigRepo_SetGet_RoundTrip(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	const clientID = "Iv1.app-client-id"
	const clientSecret = "super-secret-app-value"

	cfg := connectors.AppConfig{
		ConnectorID:  "github",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AppSlug:      "nexul-test-app",
	}
	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(ctx, cfg))

	got, err := s.ConnectorAppConfig.GetAppConfig(ctx, "github")
	require.NoError(t, err)
	assert.Equal(t, clientID, got.ClientID)
	assert.Equal(t, clientSecret, got.ClientSecret)
	assert.Equal(t, "nexul-test-app", got.AppSlug)
	assert.True(t, got.Configured())

	// Verify the secret is genuinely encrypted at rest: the raw column must
	// not contain the plaintext.
	var rawSecret string
	require.NoError(t, s.db.QueryRowContext(ctx,
		`SELECT client_secret FROM connector_app_config WHERE connector_id = ?`, "github").Scan(&rawSecret))
	assert.NotEqual(t, clientSecret, rawSecret, "client secret must not be stored as plaintext")
	assert.NotEmpty(t, rawSecret)

	// Rotating the secret overwrites
	// rather than erroring or leaving a second row.
	cfg2 := connectors.AppConfig{
		ConnectorID:  "github",
		ClientID:     "Iv1.new-client-id",
		ClientSecret: "rotated-secret-value",
		AppSlug:      "rotated-slug",
	}
	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(ctx, cfg2))

	got2, err := s.ConnectorAppConfig.GetAppConfig(ctx, "github")
	require.NoError(t, err)
	assert.Equal(t, cfg2.ClientID, got2.ClientID)
	assert.Equal(t, cfg2.ClientSecret, got2.ClientSecret)
	assert.Equal(t, cfg2.AppSlug, got2.AppSlug)

	var count int
	require.NoError(t, s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM connector_app_config WHERE connector_id = ?`, "github").Scan(&count))
	assert.Equal(t, 1, count, "rotating must overwrite the single row, not add a second")
}

// An address stored by a version that asked for one steers nothing, so the App goes on working on github.com, and saving
// the App again leaves it in the row.
func TestConnectorAppConfigRepo_AStoredServerAddressIsNotRead(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	app := connectors.AppConfig{ConnectorID: "github", ClientID: "Iv1.app", ClientSecret: "secret", AppSlug: "acme"}
	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(t.Context(), app))
	_, err := s.db.Exec(`UPDATE connector_app_config SET base_url = 'https://git.example.com'`)
	require.NoError(t, err)

	got, err := s.ConnectorAppConfig.GetAppConfig(t.Context(), "github")
	require.NoError(t, err)
	assert.Equal(t, app, got)

	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(t.Context(), app))
	var stored string
	require.NoError(t, s.db.QueryRow(`SELECT base_url FROM connector_app_config`).Scan(&stored))
	assert.Equal(t, "https://git.example.com", stored)
}

// TestConnectorAppConfigRepo_SetGet_MultipleConnectorsIndependent proves each
// connector's app config is stored independently (github's rows don't leak
// into gitlab's, or vice versa) — generic to any connector.
func TestConnectorAppConfigRepo_SetGet_MultipleConnectorsIndependent(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := context.Background()

	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(ctx, connectors.AppConfig{
		ConnectorID: "github", ClientID: "gh-id", ClientSecret: "gh-secret",
	}))

	gitlab, err := s.ConnectorAppConfig.GetAppConfig(ctx, "gitlab")
	require.NoError(t, err)
	assert.False(t, gitlab.Configured())

	github, err := s.ConnectorAppConfig.GetAppConfig(ctx, "github")
	require.NoError(t, err)
	assert.True(t, github.Configured())
}

func TestConnectorAppConfig_PrivateKeyIsEncryptedAtRestKeptByAnEditAndDroppedForAnotherApp(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(ctx, connectors.AppConfig{ConnectorID: "github", ClientID: "Iv1.acme", ClientSecret: "s3cret"}))
	require.NoError(t, s.ConnectorAppConfig.SetPrivateKey(ctx, "github", "-----BEGIN RSA PRIVATE KEY-----"))

	var raw string
	require.NoError(t, s.db.QueryRow(`SELECT private_key FROM connector_app_config WHERE connector_id = 'github'`).Scan(&raw))
	assert.NotContains(t, raw, "PRIVATE KEY")

	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(ctx, connectors.AppConfig{ConnectorID: "github", ClientID: "Iv1.acme", ClientSecret: "rotated"}))
	cfg, err := s.ConnectorAppConfig.GetAppConfig(ctx, "github")
	require.NoError(t, err)
	assert.Equal(t, "-----BEGIN RSA PRIVATE KEY-----", cfg.PrivateKey, "rotating the secret keeps the key")
	require.NoError(t, s.ConnectorAppConfig.SetAppConfig(ctx, connectors.AppConfig{ConnectorID: "github", ClientID: "Iv1.globex", ClientSecret: "rotated"}))
	cfg, err = s.ConnectorAppConfig.GetAppConfig(ctx, "github")
	require.NoError(t, err)
	assert.Empty(t, cfg.PrivateKey, "another client ID is another App, so the old App's key goes")
	assert.ErrorIs(t, s.ConnectorAppConfig.SetPrivateKey(ctx, "cloudflare", "k"), apperrs.ErrNotFound, "no registered app, no key")
}
