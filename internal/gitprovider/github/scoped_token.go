package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	githubapi "github.com/google/go-github/v71/github"

	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
)

// errAdministration ends the walk of installations at the first that has it.
var errAdministration = errors.New("holds administration")

// HoldsAdministration reports whether this person's sign-in carries Administration in any account it reaches. GitHub
// gives a user token whatever the App holds in each of them, so one account's is enough to call the token too wide.
func (c *Client) HoldsAdministration(ctx context.Context) (bool, error) {
	err := c.eachInstallation(ctx, func(inst *githubapi.Installation) error {
		if inst.GetPermissions().GetAdministration() != "" {
			return errAdministration
		}
		return nil
	})
	if errors.Is(err, errAdministration) {
		return true, nil
	}
	// A server with no such page, as a self-hosted git host that only speaks GitHub's API, has no Apps to give it.
	if errors.Is(err, apperrors.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// ScopedToken trades a person's sign-in for a token that only reads owner/name's contents, through GitHub's "Create a
// scoped access token". It answers no token at all rather than one GitHub says still holds Administration.
func ScopedToken(ctx context.Context, clientID, clientSecret, token, owner, name string, opts ...Option) (string, error) {
	if err := githubapp.ValidateRepository(owner, name); err != nil {
		return "", err
	}
	gh := New("", opts...).gh
	req, err := gh.NewRequest(http.MethodPost, fmt.Sprintf("applications/%s/token/scoped", clientID), map[string]any{
		"access_token": token, "target": owner, "repositories": []string{name}, "permissions": map[string]string{"contents": "read"},
	})
	if err != nil {
		return "", fmt.Errorf("ask for a token for %s/%s alone: %w", owner, name, err)
	}
	req.SetBasicAuth(clientID, clientSecret)
	var out struct {
		Token        string `json:"token"`
		Installation struct {
			Permissions *githubapi.InstallationPermissions `json:"permissions"`
		} `json:"installation"`
	}
	if _, err := gh.Do(ctx, req, &out); err != nil {
		return "", fmt.Errorf("ask for a token for %s/%s alone: %w", owner, name, mapErr(err))
	}
	if out.Token == "" || out.Token == token || out.Installation.Permissions.GetAdministration() != "" {
		return "", &apperrors.RefusedElsewhereError{Service: "GitHub", Reason: "it returned no narrower token"}
	}
	return out.Token, nil
}
