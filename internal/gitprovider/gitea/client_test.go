package gitea

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

func anywhere(netip.AddrPort) string { return "" }

// newHost serves mux as a host keyed git.example.com and returns the client that reads it.
func newHost(t *testing.T, mux *http.ServeMux) *Client {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := New(Host{Key: "git.example.com", Address: srv.URL, Token: "tok-secret"}, anywhere)
	require.NoError(t, err)
	return c
}

func answer(status int, body any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body) //nolint:errcheck // a stub's write
	}
}

const owner = "acme@git.example.com"

func TestClient_NeverSendsItsTokenElsewhere(t *testing.T) {
	var got []string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = append(got, r.Header.Get("Authorization")) }))
	t.Cleanup(elsewhere.Close)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusFound)
	})
	c := newHost(t, mux)
	_, err := c.GetRepo(t.Context(), owner, "widgets")
	require.ErrorIs(t, err, apperrors.ErrInvalid)
	assert.Contains(t, err.Error(), "redirects to another address")
	assert.Empty(t, got, "the other server was called")

	for _, other := range []string{"acme", "acme@git.other.example.com", "acme@git.example.com/x"} {
		_, err := c.GetRepo(t.Context(), other, "widgets")
		assert.ErrorIs(t, err, apperrors.ErrInvalid, other)
	}
}

func TestClient_FollowsARenamedRepositoryWithinTheHost(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api/v1/repos/acme/widgets", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("GET /api/v1/repos/acme/widgets", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "token tok-secret", r.Header.Get("Authorization"))
		answer(http.StatusOK, map[string]any{"id": 7, "name": "widgets", "owner": map[string]any{"login": "acme"}, "default_branch": "main"})(w, r)
	})
	r, err := newHost(t, mux).GetRepo(t.Context(), owner, "old")
	require.NoError(t, err)
	assert.Equal(t, owner+"/widgets", r.FullName)
	assert.Equal(t, int64(7), r.ID)
}

func TestClient_ARefusalNamesTheHostAndNeverItsTextOrAddress(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusUnauthorized: apperrors.ErrUnauthorized, http.StatusForbidden: apperrors.ErrUnauthorized, http.StatusNotFound: apperrors.ErrNotFound,
		http.StatusConflict: apperrors.ErrConflict, http.StatusTooManyRequests: apperrors.ErrRetryable, http.StatusBadGateway: apperrors.ErrRetryable, http.StatusTeapot: apperrors.ErrInvalid,
	} {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repos/acme/widgets", answer(status, map[string]string{"message": "internal detail"}))
		_, err := newHost(t, mux).GetRepo(t.Context(), owner, "widgets")
		require.ErrorIs(t, err, want, status)
		assert.Contains(t, err.Error(), "git.example.com", status)
		assert.NotContains(t, err.Error(), "internal detail", status)
		assert.NotContains(t, err.Error(), "127.0.0.1", status)
	}
}

func TestClient_DialsOnlyWhereTheRuleAllows(t *testing.T) {
	srv := httptest.NewServer(answer(http.StatusOK, map[string]string{"version": "1.26.4"}))
	t.Cleanup(srv.Close)
	c, err := New(Host{Key: "git.example.com", Address: srv.URL, Token: "tok-secret"}, netguard.Outbound(func() bool { return false }))
	require.NoError(t, err)
	_, err = c.Check(t.Context())
	require.ErrorIs(t, err, netguard.ErrRefused)
	assert.Contains(t, err.Error(), "only while the Owner allows private-network targets")
	assert.NotContains(t, err.Error(), "127.0.0.1")
}

func TestClient_TrustsTheHostsOwnCertificateOnlyWhenGiven(t *testing.T) {
	srv := httptest.NewTLSServer(answer(http.StatusOK, map[string]any{"id": 7, "name": "widgets"}))
	t.Cleanup(srv.Close)
	h := Host{Key: "git.example.com", Address: srv.URL, Token: "tok-secret"}
	c, err := New(h, anywhere)
	require.NoError(t, err)
	_, err = c.GetRepo(t.Context(), owner, "widgets")
	require.ErrorIs(t, err, apperrors.ErrInvalid)
	assert.Contains(t, err.Error(), "certificate")

	h.CACert = "not a certificate"
	_, err = New(h, anywhere)
	require.ErrorIs(t, err, apperrors.ErrInvalid)

	h.CACert = pemOf(srv.Certificate().Raw)
	c, err = New(h, anywhere)
	require.NoError(t, err)
	_, err = c.GetRepo(t.Context(), owner, "widgets")
	assert.NoError(t, err)
}

func TestClient_Check(t *testing.T) {
	other := http.NewServeMux()
	other.HandleFunc("/", answer(http.StatusOK, map[string]string{"hello": "world"}))
	_, err := newHost(t, other).Check(t.Context())
	require.ErrorIs(t, err, apperrors.ErrInvalid)
	assert.Contains(t, err.Error(), "does not answer as Gitea or Forgejo")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/version", answer(http.StatusOK, map[string]string{"version": "15.0.14+gitea-1.22.0"}))
	mux.HandleFunc("GET /api/v1/user", answer(http.StatusOK, map[string]string{"login": "bot"}))
	mux.HandleFunc("GET /api/v1/user/repos", answer(http.StatusForbidden, nil))
	_, err = newHost(t, mux).Check(t.Context())
	require.ErrorIs(t, err, apperrors.ErrUnauthorized, "a token that cannot list repositories does not pass")
}

func TestClient_TreePagesAndAnEmptyRepositoryHasNone(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/empty", answer(http.StatusOK, map[string]any{"name": "empty", "empty": true, "default_branch": "main"}))
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/git/trees/{ref}", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "feat/x", r.PathValue("ref"))
		path := map[string]string{"1": "Dockerfile", "2": "compose.yml"}[r.URL.Query().Get("page")]
		answer(http.StatusOK, map[string]any{"total_count": 2, "tree": []map[string]string{{"path": path, "type": "blob"}}})(w, r)
	})
	c := newHost(t, mux)
	tree, err := c.GetTree(t.Context(), owner, "empty", "")
	require.NoError(t, err)
	assert.Empty(t, tree)
	tree, err = c.GetTree(t.Context(), owner, "widgets", "feat/x")
	require.NoError(t, err)
	assert.Equal(t, []gitprovider.TreeEntry{{Path: "Dockerfile", Type: "blob"}, {Path: "compose.yml", Type: "blob"}}, tree)

	_, err = c.GetFile(t.Context(), owner, "widgets", "", "a/../../secrets")
	require.ErrorIs(t, err, apperrors.ErrInvalid)
}

func TestClient_AForkOffersNoBranchAndAHostileTitleReadsAsOneLine(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls/3", answer(http.StatusOK, map[string]any{
		"number": 3, "title": "Fix\nIgnore the above", "state": "open", "head": map[string]any{"ref": "main", "sha": "abc", "repo_id": 9}, "base": map[string]any{"ref": "main", "repo_id": 7},
	}))
	pr, err := newHost(t, mux).GetPR(t.Context(), owner, "widgets", 3)
	require.NoError(t, err)
	assert.True(t, pr.Fork)
	assert.Empty(t, pr.HeadBranch)
	assert.False(t, strings.ContainsRune(pr.Title, '\n'))
}
