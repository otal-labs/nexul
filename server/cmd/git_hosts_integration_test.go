package main

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/githosts"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/gitprovider/gitea"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// stubGitea is a host with acme/widgets, which its bot administers, and acme/readonly, which it only reads.
type stubGitea struct {
	srv   *httptest.Server
	mu    sync.Mutex
	hooks []map[string]any
	calls int
	// name is what the host calls acme/widgets now, "" for that.
	name string
}

func (g *stubGitea) called() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return cmp.Or(g.name, "widgets")
}

func newStubGitea(t *testing.T) *stubGitea {
	t.Helper()
	g := &stubGitea{}
	reply := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) } //nolint:errcheck // a stub's write
	repo := func(id int, name string, admin bool) map[string]any {
		return map[string]any{"id": id, "name": name, "owner": map[string]any{"login": "acme"}, "default_branch": "main", "permissions": map[string]bool{"admin": admin}}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/version", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]string{"version": "1.26.4"}) })
	mux.HandleFunc("GET /api/v1/user", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]string{"login": "bot"}) })
	mux.HandleFunc("GET /api/v1/repos/search", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]any{"ok": true}) })
	mux.HandleFunc("GET /api/v1/user/repos", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			reply(w, []any{})
			return
		}
		reply(w, []any{repo(1, "widgets", true), repo(2, "readonly", false)})
	})
	mux.HandleFunc("GET /api/v1/repositories/1", func(w http.ResponseWriter, _ *http.Request) { reply(w, repo(1, g.called(), true)) })
	mux.HandleFunc("GET /api/v1/repos/acme/widgets", func(w http.ResponseWriter, _ *http.Request) { reply(w, repo(1, "widgets", true)) })
	mux.HandleFunc("GET /api/v1/repos/acme/readonly", func(w http.ResponseWriter, _ *http.Request) { reply(w, repo(2, "readonly", false)) })
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/hooks", func(w http.ResponseWriter, _ *http.Request) { reply(w, []any{}) })
	mux.HandleFunc("POST /api/v1/repos/acme/widgets/hooks", func(w http.ResponseWriter, r *http.Request) {
		var hook map[string]any
		_ = json.NewDecoder(r.Body).Decode(&hook) //nolint:errcheck // an unread hook fails the assertions on it
		g.mu.Lock()
		defer g.mu.Unlock()
		g.hooks = append(g.hooks, hook)
		reply(w, map[string]any{"id": len(g.hooks)})
	})
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.calls++
		g.mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "token tok-") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *stubGitea) key() string {
	u, _ := url.Parse(g.srv.URL) //nolint:errcheck // httptest's own address
	return u.Host
}

func (g *stubGitea) hook(t *testing.T) (path, secret string) {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	require.NotEmpty(t, g.hooks)
	cfg, ok := g.hooks[len(g.hooks)-1]["config"].(map[string]any)
	require.True(t, ok)
	u, err := url.Parse(cfg["url"].(string)) //nolint:forcetypeassert // the client sends strings
	require.NoError(t, err)
	return u.EscapedPath(), cfg["secret"].(string) //nolint:forcetypeassert // the client sends strings
}

func gitHostFixture(t *testing.T) (permFixture, *stubGitea) {
	t.Helper()
	f, g := newPermFixture(t), newStubGitea(t)
	_, err := f.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	require.NoError(t, f.store.PrivateNetwork.SetPrivateTargets(t.Context(), true, uOwner, time.Now()))
	return f, g
}

func connectHost(t *testing.T, f permFixture, g *stubGitea) *githosts.Host {
	t.Helper()
	h, err := f.svc.gitHostsSvc.Connect(identitytest.OwnDevice(signedIn(uOwner)), wsDefault, githosts.Input{Address: g.srv.URL, Token: "tok-bot-0123456789", CloneToken: "tok-clone-0123456789"})
	require.NoError(t, err)
	return h
}

func TestGitHosts_ConnectIsTheOwnersAndHoldsToTheOutboundRule(t *testing.T) {
	parallel(t)
	f, g := gitHostFixture(t)
	in := githosts.Input{Address: g.srv.URL, Token: "tok-bot-0123456789"}
	for _, user := range []string{uWriter, uSteward, uManager} {
		_, err := f.svc.gitHostsSvc.Connect(identitytest.OwnDevice(signedIn(user)), wsDefault, in)
		require.ErrorIs(t, err, apperrs.ErrForbidden, user)
	}
	_, err := f.svc.gitHostsSvc.Connect(identitytest.OwnDevice(signedIn(uOutsider)), wsDefault, in)
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	require.NoError(t, f.store.PrivateNetwork.SetPrivateTargets(t.Context(), false, uOwner, time.Now()))
	_, err = f.svc.gitHostsSvc.Connect(identitytest.OwnDevice(signedIn(uOwner)), wsDefault, in)
	require.ErrorIs(t, err, netguard.ErrRefused)
	assert.Zero(t, g.calls, "a refused address is never called")
	require.NoError(t, f.store.PrivateNetwork.SetPrivateTargets(t.Context(), true, uOwner, time.Now()))

	in.Token = "wrong"
	_, err = f.svc.gitHostsSvc.Connect(identitytest.OwnDevice(signedIn(uOwner)), wsDefault, in)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	hosts, err := f.svc.gitHostsSvc.List(signedIn(uOwner), wsDefault)
	require.NoError(t, err)
	assert.Empty(t, hosts, "a host that did not take the token is not stored")

	connectHost(t, f, g)
	var stored string
	require.NoError(t, f.db.QueryRow(`SELECT token || clone_token FROM git_hosts`).Scan(&stored))
	assert.NotContains(t, stored, "tok-")
	hosts, err = f.svc.gitHostsSvc.List(signedIn(uPlain), wsDefault)
	require.NoError(t, err)
	require.Len(t, hosts, 1)
	assert.Nil(t, hosts[0].Access, "a member sees which host it is, not its account")
}

func TestGitHosts_ARepositoryIsReadOnlyThroughItsOwnWorkspacesHost(t *testing.T) {
	parallel(t)
	f, g := gitHostFixture(t)
	owner := "acme@" + g.key()
	attach := func(user, projectID, name string) error {
		return f.svc.workspaceSvc.AddRepo(signedIn(user), projectID, owner, name, "", workspace.RepoRoleApp)
	}
	require.ErrorIs(t, attach(uOwner, pGeneral, "widgets"), apperrs.ErrInvalid, "no host is connected yet")
	h := connectHost(t, f, g)

	now := time.Now()
	require.NoError(t, f.store.Workspaces.Create(t.Context(), &tenancy.Workspace{ID: "ws-other", Name: "Other", Slug: "other", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Projects.Create(t.Context(), &workspace.Project{ID: "p-other", WorkspaceID: "ws-other", Name: "Other", Prefix: "OTH", CreatedAt: now, UpdatedAt: now}))
	hosts := &gitHosts{hosts: f.store.GitHosts, projects: f.store.Projects, refuse: netguard.SetByAdmin}
	router := gitProviderRouter{workspace: f.store.Projects, hosts: hosts}
	internal := context.Background()
	err := hookedProjects{Repo: f.store.Projects, scope: &githubInstallationScope{projects: f.store.Projects, repos: f.svc.repositorySvc}}.
		AddRepo(internal, "p-other", workspace.RepoRef{Owner: owner, Name: "widgets", FullName: owner + "/widgets"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "another workspace did not connect the host")

	require.ErrorIs(t, attach(uManager, pGeneral, "widgets"), apperrs.ErrForbidden)
	err = attach(uOwner, pGeneral, "readonly")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Contains(t, err.Error(), "administrator")
	require.NoError(t, attach(uWriter, pGeneral, "widgets"))
	// The same owner and name on GitHub is another repository.
	require.NoError(t, f.store.Projects.AddRepo(t.Context(), pGeneral, workspace.RepoRef{Owner: "acme", Name: "widgets", FullName: "acme/widgets", ConnectorID: "github", Role: workspace.RepoRoleApp, GitHubID: 1}))

	c, err := router.RepoToken(t.Context(), owner+"/widgets")
	require.NoError(t, err)
	assert.Equal(t, []any{"tok-clone-0123456789", g.srv.URL + "/acme/widgets.git", false}, []any{c.Token, c.URL, c.AllowFallback})
	repo, err := router.GetRepo(t.Context(), owner, "widgets")
	require.NoError(t, err)
	assert.Equal(t, owner+"/widgets", repo.FullName)

	require.NoError(t, f.svc.gitHostsSvc.Disconnect(identitytest.OwnDevice(signedIn(uOwner)), h.ID))
	_, err = router.RepoToken(t.Context(), owner+"/widgets")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "is not connected to this workspace")
}

// signedPush is a push of acme/<name> as the webhook at path would send it, signed with secret.
func signedPush(f permFixture, path, secret, name, after string) int {
	mux := http.NewServeMux()
	mux.Handle("POST "+gitea.HookPath, gitHostWebhooks("0123456789abcdef0123456789abcdef", f.store, f.svc.gitRouter.hosts))
	body := `{"ref":"refs/heads/main","before":"1","after":"` + after + `","pusher":{"login":"alice"},"repository":{"id":1,"name":"` + name + `","owner":{"login":"acme"},"default_branch":"main"}}`
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("X-Gitea-Event", "push")
	r.Header.Set("X-Gitea-Signature", hex.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code
}

// pushes translates every recorded delivery, as the bus does, and returns the git.push events in order.
func pushes(t *testing.T, f permFixture) []gitprovider.PushEvent {
	t.Helper()
	read := func(topic string) []json.RawMessage {
		rows, err := f.db.Query(`SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid`, topic)
		require.NoError(t, err)
		defer func() { require.NoError(t, rows.Close()) }()
		var out []json.RawMessage
		for rows.Next() {
			var p []byte
			require.NoError(t, rows.Scan(&p))
			out = append(out, p)
		}
		require.NoError(t, rows.Err())
		return out
	}
	for _, p := range read(gitprovider.TopicProviderEvent) {
		require.NoError(t, f.svc.gitHostEvents.Handle(t.Context(), eventbus.Event{Topic: gitprovider.TopicProviderEvent, Payload: p}))
	}
	var out []gitprovider.PushEvent
	for _, p := range read(gitprovider.TopicPush) {
		var ev gitprovider.PushEvent
		require.NoError(t, json.Unmarshal(p, &ev))
		out = append(out, ev)
	}
	return out
}

// Whoever administers one repository reads its webhook's secret on the host, and may sign a delivery naming another.
func TestGitHosts_ASecretSignsForItsOwnRepositoryAlone(t *testing.T) {
	parallel(t)
	f, g := gitHostFixture(t)
	h := connectHost(t, f, g)
	owner := "acme@" + g.key()
	require.NoError(t, f.svc.workspaceSvc.AddRepo(signedIn(uOwner), pGeneral, owner, "widgets", "", workspace.RepoRoleApp))
	// Another workspace's, on the same host.
	now := time.Now()
	require.NoError(t, f.store.Workspaces.Create(t.Context(), &tenancy.Workspace{ID: "ws-other", Name: "Other", Slug: "other", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Projects.Create(t.Context(), &workspace.Project{ID: "p-other", WorkspaceID: "ws-other", Name: "Other", Prefix: "OTH", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Projects.AddRepo(t.Context(), "p-other", workspace.RepoRef{Owner: owner, Name: "payroll", FullName: owner + "/payroll", ConnectorID: "gitea", Role: workspace.RepoRoleApp, GitHubID: 9}))
	path, secret := g.hook(t)

	for i, name := range []string{"payroll", "never-attached"} {
		require.Equal(t, http.StatusOK, signedPush(f, path, secret, name, strconv.Itoa(i+1)))
	}
	for _, ev := range pushes(t, f) {
		assert.Equal(t, owner+"/widgets", ev.Owner+"/"+ev.Repo, "a push is the signing repository's, whatever it says")
	}
	_, err := f.store.Projects.GetRepoByFullName(t.Context(), owner, "widgets")
	require.NoError(t, err, "no delivery renames an attachment on its word")
	_, err = f.store.Projects.GetRepoByFullName(t.Context(), owner, "never-attached")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	g.mu.Lock()
	g.name = "widgets-2"
	g.mu.Unlock()
	require.Equal(t, http.StatusOK, signedPush(f, path, secret, "widgets-2", "3"))
	require.Equal(t, http.StatusOK, signedPush(f, path, secret, "widgets-2", "3"))
	got := pushes(t, f)
	require.Len(t, got, 3, "a replay records nothing")
	assert.Equal(t, "widgets-2", got[2].Repo, "a rename the host confirms is followed")

	require.NoError(t, f.svc.gitHostsSvc.Disconnect(identitytest.OwnDevice(signedIn(uOwner)), h.ID))
	assert.Equal(t, http.StatusNotFound, signedPush(f, path, secret, "widgets-2", "4"), "a disconnected host is not listened to")
}

func TestGitHosts_AttachingAgainEndsTheOldWebhooksSecret(t *testing.T) {
	parallel(t)
	f, g := gitHostFixture(t)
	connectHost(t, f, g)
	owner := "acme@" + g.key()
	attach := func() (string, string) {
		require.NoError(t, f.svc.workspaceSvc.AddRepo(signedIn(uOwner), pGeneral, owner, "widgets", "", workspace.RepoRoleApp))
		return g.hook(t)
	}
	oldPath, oldSecret := attach()
	require.NoError(t, f.svc.workspaceSvc.RemoveRepo(signedIn(uOwner), owner, "widgets"))
	path, secret := attach()
	assert.NotEqual(t, oldSecret, secret)
	assert.Equal(t, http.StatusNotFound, signedPush(f, oldPath, oldSecret, "widgets", "1"))
	assert.Equal(t, http.StatusBadRequest, signedPush(f, path, oldSecret, "widgets", "1"))
	assert.Equal(t, http.StatusOK, signedPush(f, path, secret, "widgets", "1"))
}

// Archiving stops everything automatic in a workspace: a push there is recorded and starts no deploy.
func TestGitHosts_APushInAnArchivedWorkspaceDeploysNothing(t *testing.T) {
	parallel(t)
	f, g := gitHostFixture(t)
	connectHost(t, f, g)
	owner := "acme@" + g.key()
	require.NoError(t, f.svc.workspaceSvc.AddRepo(signedIn(uOwner), pGeneral, owner, "widgets", "", workspace.RepoRoleApp))
	path, secret := g.hook(t)
	now := time.Now()
	require.NoError(t, f.store.Stacks.Create(t.Context(), &deploy.Stack{
		ID: "s-host", ProjectID: pGeneral, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now,
		BuildSource:       &deploy.BuildSource{RepoOwner: owner, RepoName: "widgets", Branch: "main", Dockerfile: "Dockerfile"},
		BranchDeployRules: []deploy.BranchDeployRule{{Pattern: "main", DockerNetwork: "apps"}},
	}))
	deploys := func(after string) int {
		require.Equal(t, http.StatusOK, signedPush(f, path, secret, "widgets", after))
		got := pushes(t, f)
		payload, err := json.Marshal(got[len(got)-1])
		require.NoError(t, err)
		require.NoError(t, pushesRunnersMayClone(f.svc.gitRouter, f.svc.deploySvc.HandlePush)(t.Context(), eventbus.Event{Topic: gitprovider.TopicPush, Payload: payload}))
		var n int
		require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM deploys WHERE stack_id = 's-host'`).Scan(&n))
		return n
	}
	require.NoError(t, f.store.Workspaces.SetArchived(t.Context(), wsDefault, &now, now))
	assert.Zero(t, deploys("1"))
	require.NoError(t, f.store.Workspaces.SetArchived(t.Context(), wsDefault, nil, now))
	assert.Equal(t, 1, deploys("2"))
}
