package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	githubapi "github.com/google/go-github/v71/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

func newTestClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	return New("test-token", WithBaseURL(u))
}

func TestNew_EmptyTokenSendsNoAuthorizationHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("expected no Authorization header, got %q", r.Header.Get("Authorization"))
		}
		_, _ = fmt.Fprint(w, repoJSON("acme", "app")) //nolint:errcheck // test server: write errors are irrelevant
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)

	c := New("", WithBaseURL(u))
	repo, err := c.GetRepo(context.Background(), "acme", "app")
	require.NoError(t, err)
	assert.Equal(t, "acme/app", repo.FullName)
}

func repoJSON(owner, name string) string {
	return fmt.Sprintf(
		`{"id":123,"name":%q,"full_name":%q,"default_branch":"main","html_url":"https://github.com/%s/%s","owner":{"login":%q}}`,
		name, owner+"/"+name, owner, name, owner,
	)
}

func prJSON(number int, title, body, state string, merged bool) string {
	mergedAt := "null"
	if merged {
		mergedAt = `"2026-10-03T22:12:53Z"`
	}
	return fmt.Sprintf(
		`{"number":%d,"title":%q,"body":%q,"state":%q,"merged_at":%s,"head":{"ref":"feature/fix","sha":"abc123"},"base":{"ref":"main"},"user":{"login":"onik97"}}`,
		number, title, body, state, mergedAt,
	)
}

func errorHandler(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintln(w, `{"message":"api error","documentation_url":"https://docs.github.com"}`) //nolint:errcheck // test server: write errors are irrelevant
	}
}

func assertErrorIs(t *testing.T, err error, target error) {
	t.Helper()
	require.Error(t, err)
	assert.ErrorIs(t, err, target)
}

func TestGetRepo(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/repos/acme/app", r.URL.Path)
			_, _ = fmt.Fprintln(w, repoJSON("acme", "app")) //nolint:errcheck // test server: write errors are irrelevant
		}))
		repo, err := c.GetRepo(context.Background(), "acme", "app")
		require.NoError(t, err)
		assert.Equal(t, "app", repo.Name)
		assert.Equal(t, "acme", repo.Owner)
		assert.Equal(t, "acme/app", repo.FullName)
		assert.Equal(t, "main", repo.DefaultBranch)
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		_, err := c.GetRepo(context.Background(), "acme", "app")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("unauthorized maps to ErrUnauthorized", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusUnauthorized))
		_, err := c.GetRepo(context.Background(), "acme", "app")
		assertErrorIs(t, err, apperrs.ErrUnauthorized)
	})
	t.Run("server error is retryable", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusInternalServerError))
		_, err := c.GetRepo(context.Background(), "acme", "app")
		assertErrorIs(t, err, apperrs.ErrRetryable)
	})
	t.Run("unmapped status returns the raw error", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusTeapot))
		_, err := c.GetRepo(context.Background(), "acme", "app")
		require.Error(t, err)
		assert.NotErrorIs(t, err, apperrs.ErrNotFound)
		assert.NotErrorIs(t, err, apperrs.ErrRetryable)
	})
}

func TestListPRs(t *testing.T) {
	t.Run("defaults to open state", func(t *testing.T) {
		var gotQuery string
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/repos/acme/app/pulls", r.URL.Path)
			gotQuery = r.URL.RawQuery
			_, _ = fmt.Fprintln(w, "["+prJSON(1, "Fix a", "Fixes #42", "open", false)+","+prJSON(2, "Fix b", "", "open", false)+"]") //nolint:errcheck // test server: write errors are irrelevant
		}))
		prs, err := c.ListPRs(context.Background(), "acme", "app", gitprovider.PROpts{})
		require.NoError(t, err)
		require.Len(t, prs, 2)
		assert.Contains(t, gotQuery, "state=open")
		assert.NotContains(t, gotQuery, "per_page")
		assert.Equal(t, "Fix a", prs[0].Title)
	})
	t.Run("honors state and limit", func(t *testing.T) {
		var gotQuery string
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.RawQuery
			_, _ = fmt.Fprintln(w, "[]") //nolint:errcheck // test server: write errors are irrelevant
		}))
		_, err := c.ListPRs(context.Background(), "acme", "app", gitprovider.PROpts{State: "closed", Limit: 25})
		require.NoError(t, err)
		assert.Contains(t, gotQuery, "state=closed")
		assert.Contains(t, gotQuery, "per_page=25")
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		_, err := c.ListPRs(context.Background(), "acme", "app", gitprovider.PROpts{})
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestGetPR(t *testing.T) {
	t.Run("success maps the pull request", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/repos/acme/app/pulls/7", r.URL.Path)
			_, _ = fmt.Fprintln(w, prJSON(7, "Fix login", "Refs TICKET-42", "open", false)) //nolint:errcheck // test server: write errors are irrelevant
		}))
		pr, err := c.GetPR(context.Background(), "acme", "app", 7)
		require.NoError(t, err)
		assert.Equal(t, 7, pr.Number)
		assert.Equal(t, "Fix login", pr.Title)
		assert.Equal(t, "abc123", pr.HeadSHA)
		assert.Equal(t, "main", pr.BaseBranch)
		assert.Equal(t, "onik97", pr.Author)
		assert.False(t, pr.Merged)
	})
	t.Run("merged PR reads as closed and merged", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintln(w, prJSON(7, "Fix login", "", "closed", true)) //nolint:errcheck // test server: write errors are irrelevant
		}))
		pr, err := c.GetPR(context.Background(), "acme", "app", 7)
		require.NoError(t, err)
		assert.Equal(t, gitprovider.PRStateClosed, pr.State)
		assert.True(t, pr.Merged)
	})
	t.Run("a fork's head reads as a fork, the repository's own does not", func(t *testing.T) {
		for _, tc := range []struct {
			head string
			fork bool
		}{{`{"id": 2, "fork": true}`, true}, {`{"id": 2}`, true}, {`{"id": 1}`, false}} {
			c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"number": 7, "state": "open", "head": {"sha": "abc123", "repo": %s}, "base": {"ref": "main", "repo": {"id": 1}}}`, tc.head) //nolint:errcheck // test server: write errors are irrelevant
			}))
			pr, err := c.GetPR(context.Background(), "acme", "app", 7)
			require.NoError(t, err)
			assert.Equal(t, tc.fork, pr.Fork, tc.head)
		}
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		_, err := c.GetPR(context.Background(), "acme", "app", 7)
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestPRsForCommit(t *testing.T) {
	t.Run("lists the PRs carrying the commit", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/repos/acme/app/commits/abc123/pulls", r.URL.Path)
			_, _ = fmt.Fprintln(w, "["+prJSON(7, "Fix login", "", "closed", true)+"]") //nolint:errcheck // test server: write errors are irrelevant
		}))
		prs, err := c.PRsForCommit(context.Background(), "acme", "app", "abc123")
		require.NoError(t, err)
		require.Len(t, prs, 1)
		assert.Equal(t, 7, prs[0].Number)
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		_, err := c.PRsForCommit(context.Background(), "acme", "app", "abc123")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
}

// mergedPRHandler answers the PR read with a merge commit and the compare of it with the build with status.
func mergedPRHandler(t *testing.T, merged bool, status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/acme/app/pulls/7" {
			mergedAt := "null"
			if merged {
				mergedAt = `"2026-10-03T22:12:53Z"`
			}
			_, _ = fmt.Fprintf(w, `{"number":7,"merged_at":%s,"merge_commit_sha":"m1"}`, mergedAt) //nolint:errcheck // test server: write errors are irrelevant
			return
		}
		assert.Equal(t, "/repos/acme/app/compare/m1...b1", r.URL.Path)
		_, _ = fmt.Fprintf(w, `{"status":%q}`, status) //nolint:errcheck // test server: write errors are irrelevant
	}
}

func TestMergedInto(t *testing.T) {
	tests := []struct {
		name   string
		status string
		want   bool
	}{
		{"the build is the merge commit", "identical", true},
		{"the build is ahead of the merge commit", "ahead", true},
		{"the build predates the merge commit", "behind", false},
		{"the build is on another branch", "diverged", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, mergedPRHandler(t, true, tt.status))
			got, err := c.MergedInto(t.Context(), "acme", "app", 7, "b1")
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
	t.Run("an unmerged PR is a conflict", func(t *testing.T) {
		c := newTestClient(t, mergedPRHandler(t, false, "ahead"))
		_, err := c.MergedInto(t.Context(), "acme", "app", 7, "b1")
		assertErrorIs(t, err, apperrs.ErrConflict)
	})
	t.Run("a build commit GitHub doesn't know maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/acme/app/pulls/7" {
				mergedPRHandler(t, true, "")(w, r)
				return
			}
			errorHandler(http.StatusNotFound)(w, r)
		}))
		_, err := c.MergedInto(t.Context(), "acme", "app", 7, "b1")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("a missing PR maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		_, err := c.MergedInto(t.Context(), "acme", "app", 7, "b1")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("an invalid repository is refused before any call", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusTeapot))
		_, err := c.MergedInto(t.Context(), "acme", "../app", 7, "b1")
		require.Error(t, err)
	})
}

func TestCreateWebhook(t *testing.T) {
	t.Run("success returns hook id", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "/repos/acme/app/hooks", r.URL.Path)
			var hook githubapi.Hook
			require.NoError(t, json.NewDecoder(r.Body).Decode(&hook))
			assert.Equal(t, webhookEvents, hook.Events)
			assert.Contains(t, hook.Events, "issues")
			assert.Equal(t, "https://example.com/hook", hook.Config.GetURL())
			assert.Equal(t, "json", hook.Config.GetContentType())
			assert.Equal(t, "s3cret", hook.Config.GetSecret())
			_, _ = fmt.Fprintln(w, `{"id":99}`) //nolint:errcheck // test server: write errors are irrelevant
		}))
		id, err := c.CreateWebhook(context.Background(), "acme", "app", gitprovider.WebhookConfig{
			URL: "https://example.com/hook", Secret: "s3cret",
		})
		require.NoError(t, err)
		assert.Equal(t, "99", id)
	})
	t.Run("validation failure maps to ErrConflict", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusUnprocessableEntity))
		_, err := c.CreateWebhook(context.Background(), "acme", "app", gitprovider.WebhookConfig{URL: "https://example.com/hook"})
		assertErrorIs(t, err, apperrs.ErrConflict)
	})
	t.Run("unauthorized maps to ErrUnauthorized", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusForbidden))
		_, err := c.CreateWebhook(context.Background(), "acme", "app", gitprovider.WebhookConfig{URL: "https://example.com/hook"})
		assertErrorIs(t, err, apperrs.ErrUnauthorized)
	})
}

func TestListWebhooks(t *testing.T) {
	t.Run("lists every page with id and url", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app/hooks", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "2" {
				_, _ = fmt.Fprintln(w, `[{"id":2,"events":["repository","check_run","push","issue_comment","issues","pull_request_review_comment","pull_request_review","pull_request"],"config":{"url":"https://b.example/hooks/github"}}]`) //nolint:errcheck // test server: write errors are irrelevant
				return
			}
			w.Header().Set("Link", `<http://x/repos/acme/app/hooks?page=2>; rel="next"`)
			_, _ = fmt.Fprintln(w, `[{"id":1,"events":["pull_request","pull_request_review","pull_request_review_comment","issues","issue_comment","push","check_run"],"config":{"url":"https://a.example/hooks/github"}}]`) //nolint:errcheck // test server: write errors are irrelevant
		})
		c := newTestClient(t, mux)
		hooks, err := c.ListWebhooks(t.Context(), "acme", "app")
		require.NoError(t, err)
		assert.Equal(t, []gitprovider.Webhook{
			{ID: "1", URL: "https://a.example/hooks/github", Stale: true},
			{ID: "2", URL: "https://b.example/hooks/github"},
		}, hooks, "a hook without repository is stale; the same events in another order are not")
	})
	t.Run("forbidden maps to ErrUnauthorized", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusForbidden))
		_, err := c.ListWebhooks(t.Context(), "acme", "app")
		assertErrorIs(t, err, apperrs.ErrUnauthorized)
	})
}

func TestUpdateWebhook(t *testing.T) {
	t.Run("sets the events and nothing else", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPatch, r.Method)
			assert.Equal(t, "/repos/acme/app/hooks/42", r.URL.Path)
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, map[string]any{"events": []any{"pull_request", "pull_request_review", "pull_request_review_comment", "issues", "issue_comment", "push", "check_run", "repository"}}, body, "the secret and url stay as they are")
			_, _ = fmt.Fprintln(w, `{"id":42}`) //nolint:errcheck // test server: write errors are irrelevant
		}))
		require.NoError(t, c.UpdateWebhook(t.Context(), "acme", "app", "42"))
	})
	t.Run("non-numeric id is invalid", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusOK))
		assertErrorIs(t, c.UpdateWebhook(t.Context(), "acme", "app", "abc"), apperrs.ErrInvalid)
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		assertErrorIs(t, c.UpdateWebhook(t.Context(), "acme", "app", "42"), apperrs.ErrNotFound)
	})
}

func TestDeleteWebhook(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodDelete, r.Method)
			assert.Equal(t, "/repos/acme/app/hooks/42", r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}))
		require.NoError(t, c.DeleteWebhook(context.Background(), "acme", "app", "42"))
	})
	t.Run("non-numeric id is invalid", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusOK))
		err := c.DeleteWebhook(context.Background(), "acme", "app", "abc")
		assertErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		err := c.DeleteWebhook(context.Background(), "acme", "app", "42")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestListInstallationRepos(t *testing.T) {
	t.Run("lists repos across every installation, paginating both levels", func(t *testing.T) {
		var installPages, repoPages []string
		mux := http.NewServeMux()
		mux.HandleFunc("/user/installations", func(w http.ResponseWriter, r *http.Request) {
			installPages = append(installPages, r.URL.Query().Get("page"))
			if r.URL.Query().Get("page") == "2" {
				_, _ = fmt.Fprintln(w, `{"installations":[{"id":20}]}`) //nolint:errcheck // test server: write errors are irrelevant
				return
			}
			w.Header().Set("Link", `<http://x/user/installations?page=2>; rel="next"`)
			_, _ = fmt.Fprintln(w, `{"installations":[{"id":10}]}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/user/installations/10/repositories", func(w http.ResponseWriter, r *http.Request) {
			repoPages = append(repoPages, "10:"+r.URL.Query().Get("page"))
			if r.URL.Query().Get("page") == "2" {
				_, _ = fmt.Fprintln(w, `{"repositories":[`+repoJSON("acme", "beta")+`]}`) //nolint:errcheck // test server: write errors are irrelevant
				return
			}
			w.Header().Set("Link", `<http://x/user/installations/10/repositories?page=2>; rel="next"`)
			_, _ = fmt.Fprintln(w, `{"repositories":[`+repoJSON("acme", "alpha")+`]}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/user/installations/20/repositories", func(w http.ResponseWriter, r *http.Request) {
			repoPages = append(repoPages, "20:"+r.URL.Query().Get("page"))
			_, _ = fmt.Fprintln(w, `{"repositories":[`+repoJSON("acme", "gamma")+`]}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		c := newTestClient(t, mux)

		repos, err := c.ListInstallationRepos(context.Background())
		require.NoError(t, err)
		require.Len(t, repos, 3)
		var names []string
		for _, r := range repos {
			names = append(names, r.Name)
		}
		assert.ElementsMatch(t, []string{"alpha", "beta", "gamma"}, names)
		assert.Len(t, installPages, 2)
		assert.ElementsMatch(t, []string{"10:1", "10:2", "20:1"}, repoPages)
	})
	t.Run("unauthorized maps to ErrUnauthorized", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/user/installations", errorHandler(http.StatusUnauthorized))
		c := newTestClient(t, mux)
		_, err := c.ListInstallationRepos(context.Background())
		assertErrorIs(t, err, apperrs.ErrUnauthorized)
	})
	t.Run("installation repos error propagates", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/user/installations", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, `{"installations":[{"id":10}]}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/user/installations/10/repositories", errorHandler(http.StatusForbidden))
		c := newTestClient(t, mux)
		_, err := c.ListInstallationRepos(context.Background())
		assertErrorIs(t, err, apperrs.ErrUnauthorized)
	})
}

// installationsJSON is a trimmed GET /user/installations body: one organisation granting selected repositories,
// one user account granting all of them.
const installationsJSON = `{"total_count":2,"installations":[
{"id":1,"account":{"login":"octo-org","id":10,"avatar_url":"https://avatars.githubusercontent.com/u/10?v=4","type":"Organization","site_admin":false},
 "repository_selection":"selected","html_url":"https://github.com/organizations/octo-org/settings/installations/1",
 "app_id":7,"app_slug":"nexul","target_id":10,"target_type":"Organization","permissions":{"checks":"read","contents":"read","issues":"write","metadata":"read"},
 "events":["push"],"created_at":"2026-09-01T10:00:00.000Z","updated_at":"2026-09-01T10:00:00.000Z","single_file_name":null,"suspended_at":null},
{"id":2,"account":{"login":"octocat","id":20,"avatar_url":"https://avatars.githubusercontent.com/u/20?v=4","type":"User","site_admin":false},
 "repository_selection":"all","html_url":"https://github.com/settings/installations/2",
 "app_id":7,"app_slug":"nexul","target_id":20,"target_type":"User","permissions":{"contents":"read","metadata":"read"},
 "events":["push"],"created_at":"2026-09-01T10:00:00.000Z","updated_at":"2026-09-01T10:00:00.000Z","single_file_name":null,"suspended_at":null}]}`

func TestListInstallations(t *testing.T) {
	t.Run("maps user and organisation installations, counting only selected repositories", func(t *testing.T) {
		var countQueries []string
		mux := http.NewServeMux()
		mux.HandleFunc("/user/installations", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprint(w, installationsJSON) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/user/installations/1/repositories", func(w http.ResponseWriter, r *http.Request) {
			countQueries = append(countQueries, r.URL.RawQuery)
			w.Header().Set("Link", `<http://x/user/installations/1/repositories?per_page=1&page=2>; rel="next"`)
			_, _ = fmt.Fprint(w, `{"total_count":3,"repositories":[`+repoJSON("octo-org", "api")+`]}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/user/installations/2/repositories", func(w http.ResponseWriter, r *http.Request) {
			t.Error("an installation granting all repositories must not be counted")
		})
		c := newTestClient(t, mux)

		got, err := c.ListInstallations(context.Background())
		require.NoError(t, err)
		three := 3
		assert.Equal(t, []*gitprovider.Installation{
			{
				ID: 1, AccountID: 10, AccountLogin: "octo-org", AccountType: "organization",
				AccountAvatarURL:    "https://avatars.githubusercontent.com/u/10?v=4",
				RepositorySelection: "selected", RepositoryCount: &three,
				HTMLURL:            "https://github.com/organizations/octo-org/settings/installations/1",
				MissingPermissions: []string{},
			},
			{
				ID: 2, AccountID: 20, AccountLogin: "octocat", AccountType: "user",
				AccountAvatarURL:    "https://avatars.githubusercontent.com/u/20?v=4",
				RepositorySelection: "all",
				HTMLURL:             "https://github.com/settings/installations/2",
				MissingPermissions:  []string{"issues", "checks"},
			},
		}, got, "an installation that has not accepted Issues: write or Checks: read says so")
		assert.Equal(t, []string{"per_page=1"}, countQueries, "the count reads one page of one item, never the whole list")
	})
	t.Run("a failed count fails the list", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/user/installations", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprint(w, installationsJSON) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/user/installations/1/repositories", errorHandler(http.StatusForbidden))
		c := newTestClient(t, mux)
		_, err := c.ListInstallations(context.Background())
		assertErrorIs(t, err, apperrs.ErrUnauthorized)
	})
}

func TestGetTree(t *testing.T) {
	t.Run("explicit ref skips resolving the default branch", func(t *testing.T) {
		var repoCalls int
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app", func(w http.ResponseWriter, r *http.Request) {
			repoCalls++
			_, _ = fmt.Fprintln(w, repoJSON("acme", "app")) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/repos/acme/app/git/trees/feature", func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "1", r.URL.Query().Get("recursive"))
			_, _ = fmt.Fprintln(w, `{"sha":"abc","tree":[{"path":"Dockerfile","type":"blob"},{"path":"src","type":"tree"}]}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		c := newTestClient(t, mux)

		entries, err := c.GetTree(context.Background(), "acme", "app", "feature")
		require.NoError(t, err)
		require.Len(t, entries, 2)
		assert.Equal(t, gitprovider.TreeEntry{Path: "Dockerfile", Type: "blob"}, entries[0])
		assert.Equal(t, 0, repoCalls)
	})
	t.Run("empty ref resolves the default branch via GetRepo", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, repoJSON("acme", "app")) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/repos/acme/app/git/trees/main", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, `{"sha":"abc","tree":[{"path":"compose.yml","type":"blob"}]}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		c := newTestClient(t, mux)

		entries, err := c.GetTree(context.Background(), "acme", "app", "")
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "compose.yml", entries[0].Path)
	})
	t.Run("repo not found while resolving default branch maps to ErrNotFound", func(t *testing.T) {
		c := newTestClient(t, errorHandler(http.StatusNotFound))
		_, err := c.GetTree(context.Background(), "acme", "app", "")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app/git/trees/feature", errorHandler(http.StatusNotFound))
		c := newTestClient(t, mux)
		_, err := c.GetTree(context.Background(), "acme", "app", "feature")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestGetFile(t *testing.T) {
	t.Run("returns decoded content at an explicit ref", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app/contents/Dockerfile", func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "feature", r.URL.Query().Get("ref"))
			_, _ = fmt.Fprintln(w, `{"type":"file","encoding":"base64","content":"RlJPTSBnbw==","name":"Dockerfile","path":"Dockerfile"}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		c := newTestClient(t, mux)

		b, err := c.GetFile(context.Background(), "acme", "app", "feature", "Dockerfile")
		require.NoError(t, err)
		assert.Equal(t, "FROM go", string(b))
	})
	t.Run("empty ref resolves the default branch via GetRepo", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, repoJSON("acme", "app")) //nolint:errcheck // test server: write errors are irrelevant
		})
		mux.HandleFunc("/repos/acme/app/contents/.env.example", func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "main", r.URL.Query().Get("ref"))
			_, _ = fmt.Fprintln(w, `{"type":"file","encoding":"base64","content":"S0VZPXZhbHVl","name":".env.example","path":".env.example"}`) //nolint:errcheck // test server: write errors are irrelevant
		})
		c := newTestClient(t, mux)

		b, err := c.GetFile(context.Background(), "acme", "app", "", ".env.example")
		require.NoError(t, err)
		assert.Equal(t, "KEY=value", string(b))
	})
	t.Run("directory path is invalid", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app/contents/src", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, `[{"type":"file","name":"main.go","path":"src/main.go"}]`) //nolint:errcheck // test server: write errors are irrelevant
		})
		c := newTestClient(t, mux)
		_, err := c.GetFile(context.Background(), "acme", "app", "main", "src")
		assertErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("not found maps to ErrNotFound", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/repos/acme/app/contents/missing.yml", errorHandler(http.StatusNotFound))
		c := newTestClient(t, mux)
		_, err := c.GetFile(context.Background(), "acme", "app", "main", "missing.yml")
		assertErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestClient_RepositorySegmentsAreCheckedBeforeEveryNamedRequest(t *testing.T) {
	calls := 0
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = fmt.Fprint(w, repoJSON("lena_acme", ".github")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	owner, name := "acme", "../../repos/globex/private-api"
	for _, tt := range []struct {
		name string
		call func() error
	}{
		{"repository", func() error { _, err := client.GetRepo(t.Context(), owner, name); return err }},
		{"pull requests", func() error { _, err := client.ListPRs(t.Context(), owner, name, gitprovider.PROpts{}); return err }},
		{"pull request", func() error { _, err := client.GetPR(t.Context(), owner, name, 1); return err }},
		{"commit pull requests", func() error { _, err := client.PRsForCommit(t.Context(), owner, name, "main"); return err }},
		{"tree", func() error { _, err := client.GetTree(t.Context(), owner, name, "main"); return err }},
		{"file", func() error { _, err := client.GetFile(t.Context(), owner, name, "main", "Dockerfile"); return err }},
		{"create webhook", func() error {
			_, err := client.CreateWebhook(t.Context(), owner, name, gitprovider.WebhookConfig{})
			return err
		}},
		{"list webhooks", func() error { _, err := client.ListWebhooks(t.Context(), owner, name); return err }},
		{"delete webhook", func() error { return client.DeleteWebhook(t.Context(), owner, name, "1") }},
		{"update webhook", func() error { return client.UpdateWebhook(t.Context(), owner, name, "1") }},
		{"issues", func() error {
			_, _, err := client.ListIssues(t.Context(), owner, name, gitprovider.IssueOpts{})
			return err
		}},
		{"issue", func() error { _, err := client.GetIssue(t.Context(), owner, name, 1); return err }},
		{"create issue", func() error {
			_, err := client.CreateIssue(t.Context(), owner, name, gitprovider.IssueInput{})
			return err
		}},
		{"update issue", func() error {
			_, err := client.UpdateIssue(t.Context(), owner, name, 1, gitprovider.IssuePatch{})
			return err
		}},
		{"issue comments", func() error { _, err := client.ListIssueComments(t.Context(), owner, name, 1, time.Time{}); return err }},
		{"create issue comment", func() error { _, err := client.CreateIssueComment(t.Context(), owner, name, 1, "hi"); return err }},
		{"update issue comment", func() error { _, err := client.UpdateIssueComment(t.Context(), owner, name, 1, "hi"); return err }},
		{"delete issue comment", func() error { return client.DeleteIssueComment(t.Context(), owner, name, 1) }},
	} {
		t.Run(tt.name, func(t *testing.T) { require.ErrorIs(t, tt.call(), apperrs.ErrInvalid); assert.Zero(t, calls) })
	}
	for _, owner := range []string{"..", "acme/other", `acme\other`, "acme%2fother"} {
		_, err := client.GetRepo(t.Context(), owner, "api")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.Zero(t, calls)
	}
	got, err := client.GetRepo(t.Context(), "lena_acme", ".github")
	require.NoError(t, err)
	assert.Equal(t, "lena_acme/.github", got.FullName)
	assert.Equal(t, 1, calls)
}

// TestCompare reads what a push changed in one call, a binary's missing patch kept empty, and maps a refusal to the
// shared not-found error.
func TestCompare(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/app/compare/beef...c0ffee", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, `{"files":[{"filename":"a.env","status":"added","patch":"@@ -0,0 +1 @@\n+A=1"},{"filename":"logo.png","status":"added"}]}`) //nolint:errcheck // test server: write errors are irrelevant
	})
	c := newTestClient(t, mux)

	got, err := c.Compare(context.Background(), "acme", "app", "beef", "c0ffee")
	require.NoError(t, err)
	assert.Equal(t, []gitprovider.FileDiff{{Path: "a.env", Status: "added", Patch: "@@ -0,0 +1 @@\n+A=1"}, {Path: "logo.png", Status: "added"}}, got)
	_, err = c.Compare(context.Background(), "acme", "app", "beef", "gone")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestPRFiles reads every page of a pull request's files up to the most a diff holds, and says when there are more.
func TestPRFiles(t *testing.T) {
	pages := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/app/pulls/7/files", func(w http.ResponseWriter, r *http.Request) {
		pages++
		page, _ := strconv.Atoi(r.URL.Query().Get("page")) //nolint:errcheck // the first page names none
		w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=%d>; rel="next"`, r.Host, r.URL.Path, max(page, 1)+1))
		file := `{"filename":"new.go","previous_filename":"old.go","status":"renamed","additions":1,"deletions":2,"patch":"@@ -1 +1 @@"}`
		_, _ = fmt.Fprintf(w, "[%s]", strings.TrimSuffix(strings.Repeat(file+",", 100), ",")) //nolint:errcheck // test server: write errors are irrelevant
	})
	c := newTestClient(t, mux)

	files, more, err := c.PRFiles(t.Context(), "acme", "app", 7)
	require.NoError(t, err)
	assert.True(t, more)
	assert.Equal(t, 3, pages)
	assert.Len(t, files, gitprovider.MaxDiffFiles)
	assert.Equal(t, gitprovider.PRFile{Path: "new.go", PreviousPath: "old.go", Status: "renamed", Additions: 1, Deletions: 2, Patch: "@@ -1 +1 @@"}, files[0])
	_, _, err = c.PRFiles(t.Context(), "acme", "app", 8)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestNew_RefusesALinkLocalEnterpriseBase: go-github's own default client dials anything, so New passes netguard's and
// an admin-set GitHub Enterprise base on the metadata service's address is refused (ADR 0329).
func TestNew_RefusesALinkLocalEnterpriseBase(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err := New("test-token", WithBaseURL(&url.URL{Scheme: "http", Host: "169.254.169.254", Path: "/api/v3/"})).GetRepo(ctx, "acme", "app")
	require.ErrorIs(t, err, netguard.ErrRefused)
}
