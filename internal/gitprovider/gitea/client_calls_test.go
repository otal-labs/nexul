package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
)

// pages answers each page of a list with its items, then an empty one, as these hosts do past the last.
func pages(t *testing.T, items ...[]map[string]any) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		assert.NoError(t, err)
		if page > len(items) {
			answer(http.StatusOK, []string{})(w, r)
			return
		}
		answer(http.StatusOK, items[page-1])(w, r)
	}
}

// TestClient_EveryCallPassesOnTheHostsRefusal: a call that swallowed one would read as an empty list or a done write.
func TestClient_EveryCallPassesOnTheHostsRefusal(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/", answer(http.StatusForbidden, nil))
	c := newHost(t, mux)
	closed := "closed"
	for name, call := range map[string]func(context.Context) error{
		"check read": c.CheckRead,
		"list repos": func(ctx context.Context) error { _, err := c.ListRepos(ctx); return err },
		"list pulls": func(ctx context.Context) error {
			_, err := c.ListPRs(ctx, owner, "widgets", gitprovider.PROpts{})
			return err
		},
		"get pull":       func(ctx context.Context) error { _, err := c.GetPR(ctx, owner, "widgets", 3); return err },
		"pulls of":       func(ctx context.Context) error { _, err := c.PRsForCommit(ctx, owner, "widgets", "abc"); return err },
		"merged into":    func(ctx context.Context) error { _, err := c.MergedInto(ctx, owner, "widgets", 3, "abc"); return err },
		"list webhooks":  func(ctx context.Context) error { _, err := c.ListWebhooks(ctx, owner, "widgets"); return err },
		"update webhook": func(ctx context.Context) error { return c.UpdateWebhook(ctx, owner, "widgets", "5") },
		"delete webhook": func(ctx context.Context) error { return c.DeleteWebhook(ctx, owner, "widgets", "5") },
		"tree":           func(ctx context.Context) error { _, err := c.GetTree(ctx, owner, "widgets", "main"); return err },
		"default tree":   func(ctx context.Context) error { _, err := c.GetTree(ctx, owner, "widgets", ""); return err },
		"file": func(ctx context.Context) error {
			_, err := c.GetFile(ctx, owner, "widgets", "main", "a.yml")
			return err
		},
		"close": func(ctx context.Context) error {
			_, err := c.UpdateIssue(ctx, owner, "widgets", 3, gitprovider.IssuePatch{State: &closed})
			return err
		},
		"comment": func(ctx context.Context) error {
			_, err := c.CreateIssueComment(ctx, owner, "widgets", 3, "hi")
			return err
		},
		"create webhook": func(ctx context.Context) error {
			_, err := c.CreateWebhook(ctx, owner, "widgets", gitprovider.WebhookConfig{})
			return err
		},
	} {
		require.ErrorIs(t, call(t.Context()), apperrors.ErrUnauthorized, name)
	}
}

func TestClient_IssuesAreGitHubsAlone(t *testing.T) {
	t.Parallel()
	c := newHost(t, http.NewServeMux())
	title, closed := "New", "closed"
	for name, call := range map[string]func(context.Context) error{
		"list": func(ctx context.Context) error {
			_, _, err := c.ListIssues(ctx, owner, "widgets", gitprovider.IssueOpts{})
			return err
		},
		"get": func(ctx context.Context) error { _, err := c.GetIssue(ctx, owner, "widgets", 3); return err },
		"create": func(ctx context.Context) error {
			_, err := c.CreateIssue(ctx, owner, "widgets", gitprovider.IssueInput{})
			return err
		},
		"list comments": func(ctx context.Context) error {
			_, err := c.ListIssueComments(ctx, owner, "widgets", 3, time.Time{})
			return err
		},
		"edit a comment": func(ctx context.Context) error {
			_, err := c.UpdateIssueComment(ctx, owner, "widgets", 9, "x")
			return err
		},
		"drop a comment": func(ctx context.Context) error { return c.DeleteIssueComment(ctx, owner, "widgets", 9) },
		"rename beside a close": func(ctx context.Context) error {
			_, err := c.UpdateIssue(ctx, owner, "widgets", 3, gitprovider.IssuePatch{State: &closed, Title: &title})
			return err
		},
		"nothing to change": func(ctx context.Context) error {
			_, err := c.UpdateIssue(ctx, owner, "widgets", 3, gitprovider.IssuePatch{})
			return err
		},
	} {
		err := call(t.Context())
		require.ErrorIs(t, err, apperrors.ErrInvalid, name)
		require.ErrorContains(t, err, "GitHub only", name)
	}
}

func TestClient_ListReposWalksEveryPage(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/user/repos", pages(t,
		[]map[string]any{{"id": 1, "name": "widgets", "owner": map[string]any{"login": "acme"}, "permissions": map[string]any{"admin": true}, "html_url": "https://internal.example.net/acme/widgets"}},
		[]map[string]any{{"id": 2, "name": "shop", "owner": map[string]any{"login": "bob"}}}))
	c := newHost(t, mux)
	repos, err := c.ListRepos(t.Context())
	require.NoError(t, err)
	require.Len(t, repos, 2)
	assert.Equal(t, owner+"/widgets", repos[0].FullName)
	assert.True(t, repos[0].Admin)
	assert.Equal(t, c.host.Address+"/acme/widgets", repos[0].HTMLURL, "the connected address, whatever the host calls itself")
	assert.Equal(t, "bob@git.example.com/shop", repos[1].FullName)
}

func TestClient_ListPRsStopsAtTheLimit(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls", pages(t,
		[]map[string]any{{"number": 5}, {"number": 4}}, []map[string]any{{"number": 3}, {"number": 2}}))
	c := newHost(t, mux)
	for limit, want := range map[int][]int{3: {5, 4, 3}, 0: {5, 4, 3, 2}} {
		prs, err := c.ListPRs(t.Context(), owner, "widgets", gitprovider.PROpts{Limit: limit})
		require.NoError(t, err)
		got := []int{}
		for _, p := range prs {
			got = append(got, p.Number)
		}
		assert.Equal(t, want, got)
	}
}

func TestClient_PRsForCommit(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/commits/merged/pull", answer(http.StatusOK, map[string]any{"number": 7}))
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls", pages(t, []map[string]any{
		{"number": 9, "head": map[string]any{"sha": "head"}}, {"number": 8, "head": map[string]any{"sha": "other"}}}))
	c := newHost(t, mux)
	for sha, want := range map[string]int{"merged": 7, "head": 9} {
		prs, err := c.PRsForCommit(t.Context(), owner, "widgets", sha)
		require.NoError(t, err)
		require.Len(t, prs, 1, sha)
		assert.Equal(t, want, prs[0].Number)
	}
	prs, err := c.PRsForCommit(t.Context(), owner, "widgets", "nobodys")
	require.NoError(t, err)
	assert.Empty(t, prs)
}

func TestClient_MergedInto(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls/1", answer(http.StatusOK, map[string]any{"number": 1, "merged": false}))
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls/2", answer(http.StatusOK, map[string]any{"number": 2, "merged": true, "merge_commit_sha": "m2"}))
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/compare/has...m2", answer(http.StatusOK, map[string]any{"total_commits": 0}))
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/compare/lacks...m2", answer(http.StatusOK, map[string]any{"total_commits": 2}))
	c := newHost(t, mux)
	_, err := c.MergedInto(t.Context(), owner, "widgets", 1, "has")
	require.ErrorIs(t, err, apperrors.ErrConflict, "one that has not merged is in nothing")
	for sha, want := range map[string]bool{"has": true, "lacks": false} {
		in, err := c.MergedInto(t.Context(), owner, "widgets", 2, sha)
		require.NoError(t, err)
		assert.Equal(t, want, in, sha)
	}
	_, err = c.MergedInto(t.Context(), owner, "widgets", 2, "gone")
	require.ErrorIs(t, err, apperrors.ErrNotFound)
}

func TestClient_WebhooksThatMissAnEventAreStale(t *testing.T) {
	t.Parallel()
	hook := func(id int, active bool, events ...string) map[string]any {
		return map[string]any{"id": id, "active": active, "events": events, "config": map[string]string{"url": "https://nexul.example.com/hooks"}}
	}
	needed := []string{"push", "delete", "pull_request", "pull_request_comment"}
	var sent []apiHook
	keep := func(w http.ResponseWriter, r *http.Request) {
		var in apiHook
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&in))
		sent = append(sent, in)
		answer(http.StatusCreated, map[string]any{"id": 41})(w, r)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/hooks", pages(t,
		[]map[string]any{hook(1, true, append([]string{"status"}, needed...)...), hook(2, true, append([]string{"action_run_success"}, needed...)...)},
		[]map[string]any{hook(3, true, needed...), hook(4, true, "push", "status"), hook(5, false, append([]string{"status"}, needed...)...)}))
	mux.HandleFunc("POST /api/v1/repos/acme/widgets/hooks", keep)
	mux.HandleFunc("PATCH /api/v1/repos/acme/widgets/hooks/41", keep)
	mux.HandleFunc("DELETE /api/v1/repos/acme/widgets/hooks/41", answer(http.StatusNoContent, nil))
	c := newHost(t, mux)
	hooks, err := c.ListWebhooks(t.Context(), owner, "widgets")
	require.NoError(t, err)
	stale := map[string]bool{}
	for _, h := range hooks {
		stale[h.ID] = h.Stale
		assert.Equal(t, "https://nexul.example.com/hooks", h.URL)
	}
	assert.Equal(t, map[string]bool{"1": false, "2": false, "3": true, "4": true, "5": true}, stale)

	id, err := c.CreateWebhook(t.Context(), owner, "widgets", gitprovider.WebhookConfig{URL: "https://nexul.example.com/hooks", Secret: "hook-secret"})
	require.NoError(t, err)
	assert.Equal(t, "41", id)
	require.NoError(t, c.UpdateWebhook(t.Context(), owner, "widgets", id))
	require.NoError(t, c.DeleteWebhook(t.Context(), owner, "widgets", id))
	require.Len(t, sent, 2)
	assert.Equal(t, map[string]string{"url": "https://nexul.example.com/hooks", "content_type": "json", "secret": "hook-secret"}, sent[0].Config)
	for _, in := range sent {
		assert.True(t, in.Active)
		assert.Subset(t, in.Events, needed)
	}
	assert.Empty(t, sent[1].Config, "an update leaves the address and secret there")
}

func TestClient_ClosesAPullRequestAndCommentsOnIt(t *testing.T) {
	t.Parallel()
	var sent []map[string]string
	keep := func(body any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var in map[string]string
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&in))
			sent = append(sent, in)
			answer(http.StatusCreated, body)(w, r)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/v1/repos/acme/widgets/issues/3", keep(map[string]any{"number": 3, "state": "closed"}))
	mux.HandleFunc("POST /api/v1/repos/acme/widgets/issues/3/comments", keep(map[string]any{"id": 9, "body": "Deployed", "user": map[string]any{"login": "bot"}}))
	c := newHost(t, mux)
	closed := "closed"
	issue, err := c.UpdateIssue(t.Context(), owner, "widgets", 3, gitprovider.IssuePatch{State: &closed})
	require.NoError(t, err)
	assert.Equal(t, "closed", issue.State)
	comment, err := c.CreateIssueComment(t.Context(), owner, "widgets", 3, "Deployed")
	require.NoError(t, err)
	assert.Equal(t, int64(9), comment.ID)
	assert.Equal(t, "bot", comment.Author)
	assert.Equal(t, []map[string]string{{"state": "closed"}, {"body": "Deployed"}}, sent)
}

func TestClient_GetFileReadsItAsItIsAtItsRef(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/raw/{path...}", func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte(r.PathValue("path") + "@" + r.URL.Query().Get("ref")))
		assert.NoError(t, err)
	})
	c := newHost(t, mux)
	for ref, want := range map[string]string{"": "deploy/my file#1.yml@", "v1": "deploy/my file#1.yml@v1"} {
		raw, err := c.GetFile(t.Context(), owner, "widgets", ref, "/deploy/my file#1.yml")
		require.NoError(t, err)
		assert.Equal(t, want, string(raw))
	}
}

func TestClient_AnAnswerThatIsNoneSaysWhatWentWrong(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/html", func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("<html>Sign in</html>"))
		assert.NoError(t, err)
	})
	mux.HandleFunc("GET /api/v1/repos/acme/cut", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, err := w.Write([]byte(`{"id":`))
		assert.NoError(t, err)
	})
	mux.HandleFunc("GET /api/v1/repos/acme/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Path, http.StatusFound)
	})
	mux.HandleFunc("GET /api/v1/repos/acme/busy", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "90000")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	c := newHost(t, mux)
	for name, want := range map[string]error{"html": apperrors.ErrInvalid, "cut": apperrors.ErrRetryable, "loop": apperrors.ErrRetryable, "busy": apperrors.ErrRetryable} {
		_, err := c.GetRepo(t.Context(), owner, name)
		require.ErrorIs(t, err, want, name)
		assert.NotContains(t, err.Error(), "127.0.0.1", name)
	}
	_, err := c.GetRepo(t.Context(), owner, "busy")
	var wait *apperrors.RetryAfterError
	require.ErrorAs(t, err, &wait)
	assert.Equal(t, time.Hour, wait.Wait, "a host cannot put its repositories off for longer")

	gone, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = c.GetRepo(gone, owner, "html")
	require.ErrorIs(t, err, context.Canceled)
	assert.False(t, errors.Is(err, apperrors.ErrRetryable), "a caller that went away says nothing of the host")

	srv := httptest.NewServer(mux)
	srv.Close()
	away, err := New(Host{Key: "git.example.com", Address: srv.URL}, anywhere)
	require.NoError(t, err)
	_, err = away.GetRepo(t.Context(), owner, "html")
	require.ErrorIs(t, err, apperrors.ErrRetryable)
	assert.NotContains(t, err.Error(), "127.0.0.1")
}

func TestClient_RepoByIDTakesNoOtherRepositorysAnswer(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repositories/7", answer(http.StatusOK, map[string]any{"id": 8, "name": "other"}))
	c := newHost(t, mux)
	_, err := c.repoByID(t.Context(), 7)
	require.ErrorIs(t, err, apperrors.ErrInvalid)
	_, err = c.repoByID(t.Context(), 9)
	require.ErrorIs(t, err, apperrors.ErrNotFound)
}
