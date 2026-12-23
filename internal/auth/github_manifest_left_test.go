package auth_test

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// leavingConverter is somebody who closes the setup page while GitHub answers.
type leavingConverter struct {
	*manifestConverter
	leave func()
}

func (c leavingConverter) Convert(ctx context.Context, code string) (auth.GitHubAppCredentials, error) {
	c.leave()
	if ctx.Err() != nil {
		return auth.GitHubAppCredentials{}, ctx.Err()
	}
	return c.manifestConverter.Convert(ctx, code)
}

// GitHub gives a new App's secrets once, and a second try finds the App's name taken.
func TestCompleteGitHubManifest_ThePageIsClosedMeanwhile_TheAppIsKept(t *testing.T) {
	t.Parallel()
	store := migrated.Store(t)
	_, err := store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, store.SetupCodes.ReplaceSetupCode(t.Context(), crypto.Digest("setup-code"), now, now.Add(time.Hour)))
	ctx, leave := context.WithCancel(t.Context())
	converter := leavingConverter{&manifestConverter{app: auth.GitHubAppCredentials{ClientID: "Iv1.acme", ClientSecret: "fixture-secret", Slug: "nexul-acme", PrivateKey: "fixture-key"}}, leave}
	svc := auth.NewService(auth.Config{Secret: []byte("fixture-signing-key"), Users: store.Users, Settings: store.Settings, SetupCodes: store.SetupCodes, GitHubManifest: converter, GitHubManifestStore: store.GitHubManifests, Now: time.Now})
	pass, err := svc.UnlockSetup(t.Context(), "127.0.0.1", "setup-code")
	require.NoError(t, err)
	started, err := svc.StartGitHubManifest(t.Context(), auth.SetupUserID, pass.Token)
	require.NoError(t, err)

	register, err := url.Parse(started["url"].(string))
	require.NoError(t, err)

	require.NoError(t, svc.CompleteGitHubManifest(ctx, auth.SetupUserID, pass.Token, register.Query().Get("state"), "conversion-code"))
	cfg, err := store.ConnectorAppConfig.GetAppConfig(t.Context(), "github")
	require.NoError(t, err)
	assert.Equal(t, "fixture-key", cfg.PrivateKey)
}
