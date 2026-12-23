package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/workspace"
)

// openProjects lets the caller open only the projects it names.
type openProjects map[string]bool

func (o openProjects) RequireProject(_ context.Context, projectID string, _ permissions.Action) error {
	if !o[projectID] {
		return apperrs.ErrNotFound
	}
	return nil
}

type cloneCredentials map[string]runner.CloneCredentials

func (c cloneCredentials) RepoToken(_ context.Context, repo string) (runner.CloneCredentials, error) {
	return c[repo], nil
}

// TestCloneTokens_OnlyForARepositoryOfAProjectThePersonOpens: a token reaches a person's computer only for a repository
// of a project they may open, and only one minted for that repository, never the instance's connector token.
func TestCloneTokens_OnlyForARepositoryOfAProjectThePersonOpens(t *testing.T) {
	t.Parallel()
	tokens := cloneTokens{
		repos: &fakeGitRepoResolver{repos: map[string]workspace.RepoRef{
			"acme/api":    {ProjectID: "p-api"},
			"acme/secret": {ProjectID: "p-secret"},
			"acme/legacy": {ProjectID: "p-api"},
		}},
		access: openProjects{"p-api": true},
		git: cloneCredentials{
			"acme/api":    {Token: "repo-tok"},
			"acme/secret": {Token: "secret-tok"},
			"acme/legacy": {Token: "connector-tok", AllowFallback: true},
		},
	}
	tests := []struct {
		repository string
		want       string
	}{
		{"acme/api", "repo-tok"},
		{"acme/secret", ""},
		{"acme/legacy", ""},
		{"acme/unlinked", ""},
	}
	for _, tt := range tests {
		t.Run(tt.repository, func(t *testing.T) {
			t.Parallel()
			got, err := tokens.token(t.Context(), tt.repository)
			if tt.want == "" {
				require.Error(t, err)
				assert.Empty(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestRepoToken_WithNoKeyNeverHandsOutASignInThatMayDeleteRepositories: before a key is set a machine clones with the
// connected account's sign-in, which carries whatever the App holds in every account it reaches.
func TestRepoToken_WithNoKeyNeverHandsOutASignInThatMayDeleteRepositories(t *testing.T) {
	t.Parallel()
	plain := `{"contents":"read","issues":"write"}`
	wide := `{"administration":"write","contents":"read"}`
	for name, tt := range map[string]struct {
		acme, globex string
		listStatus   int
		status       int
		answer       string
		want         string
		refused      error
		says         string
		exchanged    bool
	}{
		"no account has the permission": {acme: plain, globex: plain, want: "ghu_wide"},
		"the repository's account has it": {acme: wide, globex: plain, status: 200, answer: `{"token":"ghu_narrow","installation":{"permissions":{"contents":"read"}}}`,
			want: "ghu_narrow", exchanged: true},
		"another account has it": {acme: plain, globex: wide, status: 200, answer: `{"token":"ghu_narrow"}`, want: "ghu_narrow", exchanged: true},
		"GitHub refuses":         {acme: wide, globex: plain, status: 404, answer: `{"message":"Not Found"}`, refused: apperrs.ErrForbidden, exchanged: true},
		"GitHub answers a wide one": {acme: wide, globex: plain, status: 200, answer: `{"token":"ghu_other","installation":{"permissions":{"administration":"write"}}}`,
			refused: apperrs.ErrForbidden, exchanged: true},
		"GitHub answers the same one": {acme: wide, globex: plain, status: 200, answer: `{"token":"ghu_wide"}`, refused: apperrs.ErrForbidden, exchanged: true},
		"GitHub is down":              {acme: wide, globex: plain, status: 502, answer: `{}`, refused: apperrs.ErrRetryable, exchanged: true},
		"a host that has no Apps":     {listStatus: 404, want: "ghu_wide"},
		"GitHub refuses to say":       {listStatus: 403, refused: apperrs.ErrForbidden},
		"the sign-in has run out":     {listStatus: 401, refused: apperrs.ErrForbidden, says: "connect GitHub again"},
		"GitHub won't say":            {listStatus: 502, refused: apperrs.ErrRetryable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			asked := ""
			mux := http.NewServeMux()
			mux.HandleFunc("GET /user/installations", func(w http.ResponseWriter, _ *http.Request) {
				if tt.listStatus != 0 {
					w.WriteHeader(tt.listStatus)
				}
				_, _ = fmt.Fprintf(w, `{"total_count":2,"installations":[{"id":1,"account":{"login":"acme"},"permissions":%s},{"id":2,"account":{"login":"globex"},"permissions":%s}]}`, tt.acme, tt.globex) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			})
			mux.HandleFunc("POST /applications/Iv1.acme/token/scoped", func(w http.ResponseWriter, r *http.Request) {
				id, secret, _ := r.BasicAuth()
				assert.Equal(t, "Iv1.acme s3cret", id+" "+secret, "GitHub takes this one from the App, not the person")
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				asked = string(body)
				w.WriteHeader(tt.status)
				_, _ = fmt.Fprint(w, tt.answer) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			router := gitProviderRouter{
				connectors: &fakeGitTokenResolver{tokens: map[string]string{"github": "ghu_wide"}},
				appConfigs: &fakeAppConfigStore{cfgs: map[string]connectors.AppConfig{"github": {ConnectorID: "github", ClientID: "Iv1.acme", ClientSecret: "s3cret", BaseURL: srv.URL}}},
			}
			got, err := router.RepoToken(t.Context(), "acme/api")
			assert.Equal(t, tt.exchanged, asked != "")
			plan, planErr := router.unattachedClone(t.Context(), "workspace-default", "acme", "api")
			assert.Equal(t, got, plan, "a build plan clones with no more than a deploy does")
			assert.Equal(t, err != nil && !got.AllowFallback, planErr != nil)
			if tt.exchanged {
				assert.JSONEq(t, `{"access_token":"ghu_wide","target":"acme","repositories":["api"],"permissions":{"contents":"read"}}`, asked)
			}
			if tt.refused != nil {
				require.ErrorIs(t, err, tt.refused)
				assert.NotContains(t, err.Error(), "ghu_")
				assert.Equal(t, runner.CloneCredentials{}, got, "and the machine's own sign-in is no way round")
				if errors.Is(tt.refused, apperrs.ErrForbidden) {
					assert.ErrorContains(t, err, cmp.Or(tt.says, "add the App's private key"))
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, runner.CloneCredentials{Token: tt.want, AllowFallback: true}, got)
		})
	}
}
