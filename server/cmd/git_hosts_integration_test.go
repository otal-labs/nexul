package main

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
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
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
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
	// stalled holds every answer back until it is closed.
	stalled chan struct{}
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
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls/7", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"number": 7, "state": "open", "head": map[string]any{"sha": "h1", "repo_id": 1}, "base": map[string]any{"repo_id": 1}})
	})
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/commits/h1/status", func(w http.ResponseWriter, _ *http.Request) { reply(w, map[string]any{"statuses": []any{}}) })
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
		stalled := g.stalled
		g.mu.Unlock()
		if stalled != nil {
			<-stalled
		}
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
	computer := cloneTokens{repos: f.store.Projects, access: f.svc.accessSvc, git: router}
	_, err = computer.token(signedIn(uOwner), owner+"/widgets")
	require.Error(t, err, "a person's computer never gets the workspace's token")
	_, err = computer.credentials(signedIn(uOutsider), owner+"/widgets")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	plan, err := router.unattachedClone(t.Context(), "workspace-default", owner, "widgets")
	require.NoError(t, err)
	assert.Equal(t, c, plan)
	_, err = router.unattachedClone(t.Context(), "ws-other", owner, "widgets")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a workspace plans no repository of a host it did not connect")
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
	return hostDelivery(f, path, secret, "push", `{"ref":"refs/heads/main","before":"1","after":"`+after+`","pusher":{"login":"alice"},"repository":{"id":1,"name":"`+name+`","owner":{"login":"acme"},"default_branch":"main"}}`)
}

func hostDelivery(f permFixture, path, secret, event, body string) int {
	mux := http.NewServeMux()
	mux.Handle("POST "+gitea.HookPath, gitHostWebhooks("0123456789abcdef0123456789abcdef", f.store, f.svc.gitRouter.hosts))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("X-Gitea-Event", event)
	r.Header.Set("X-Gitea-Signature", hex.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code
}

func recordedEvents(t *testing.T, f permFixture, topic string) []eventbus.Event {
	t.Helper()
	rows, err := f.db.Query(`SELECT id, payload FROM outbox WHERE topic = ? ORDER BY rowid`, topic)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []eventbus.Event
	for rows.Next() {
		ev := eventbus.Event{Topic: topic}
		require.NoError(t, rows.Scan(&ev.ID, &ev.Payload))
		out = append(out, ev)
	}
	require.NoError(t, rows.Err())
	return out
}

// translate hands every recorded delivery to the translator, as the bus does; what needs its host stays queued.
func translate(t *testing.T, f permFixture) {
	t.Helper()
	for _, ev := range recordedEvents(t, f, gitprovider.TopicProviderEvent) {
		require.NoError(t, f.svc.gitHostEvents.Handle(t.Context(), ev))
	}
}

func recordedPushes(t *testing.T, f permFixture) []gitprovider.PushEvent {
	t.Helper()
	var out []gitprovider.PushEvent
	for _, ev := range recordedEvents(t, f, gitprovider.TopicPush) {
		var p gitprovider.PushEvent
		require.NoError(t, json.Unmarshal(ev.Payload, &p))
		out = append(out, p)
	}
	return out
}

// askHosts runs the hosts' queues until the test or stop ends them.
func askHosts(t *testing.T, f permFixture) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		f.svc.gitHostEvents.Run(ctx, f.store.CommitsTo(storage.GitHostDeliveryWrites...).Next, slog.New(slog.DiscardHandler))
	}()
	return func() { cancel(); <-ended }
}

func queued(t *testing.T, f permFixture) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM git_host_deliveries`).Scan(&n))
	return n
}

// pushes is every git.push there is once the recorded deliveries are through.
func pushes(t *testing.T, f permFixture) []gitprovider.PushEvent {
	t.Helper()
	translate(t, f)
	defer askHosts(t, f)()
	require.Eventually(t, func() bool { return queued(t, f) == 0 }, 10*time.Second, 5*time.Millisecond)
	return recordedPushes(t, f)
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

// One host that takes a call and never answers holds up its own pull requests alone.
func TestGitHosts_AStalledHostHoldsUpNoOther(t *testing.T) {
	parallel(t)
	f, stalled := gitHostFixture(t)
	healthy := newStubGitea(t)
	type hook struct{ path, secret string }
	hooks := map[*stubGitea]hook{}
	for _, g := range []*stubGitea{stalled, healthy} {
		connectHost(t, f, g)
		require.NoError(t, f.svc.workspaceSvc.AddRepo(signedIn(uOwner), pGeneral, "acme@"+g.key(), "widgets", "", workspace.RepoRoleApp))
		path, secret := g.hook(t)
		hooks[g] = hook{path, secret}
	}
	release := make(chan struct{})
	stalled.mu.Lock()
	stalled.stalled = release
	stalled.mu.Unlock()
	opened := func(g *stubGitea) {
		body := `{"action":"opened","repository":{"id":1,"name":"widgets","owner":{"login":"acme"}},"pull_request":{"number":7,"title":"Widgets","state":"open","head":{"ref":"x","sha":"h1","repo_id":1},"base":{"ref":"main","repo_id":1}}}`
		require.Equal(t, http.StatusOK, hostDelivery(f, hooks[g].path, hooks[g].secret, "pull_request", body))
		translate(t, f)
	}
	stop := askHosts(t, f)
	defer stop()
	defer close(release)
	calls := func(g *stubGitea) int {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.calls
	}
	before := calls(stalled)
	opened(stalled)
	require.Eventually(t, func() bool { return calls(stalled) > before }, 20*time.Second, 5*time.Millisecond)

	for i, g := range []*stubGitea{healthy, stalled} {
		require.Equal(t, http.StatusOK, signedPush(f, hooks[g].path, hooks[g].secret, "widgets", "9"))
		translate(t, f)
		require.Len(t, recordedPushes(t, f), i+1, "a push asks no host, not even its own")
	}
	opened(healthy)
	require.Eventually(t, func() bool { return len(recordedEvents(t, f, gitprovider.TopicPROpened)) == 1 }, 10*time.Second, 5*time.Millisecond, "well before the stalled call gives up, after 20s")
	assert.Contains(t, string(recordedEvents(t, f, gitprovider.TopicPROpened)[0].Payload), healthy.key())
	// The healthy host's leaves the queue just after its event is out.
	require.Eventually(t, func() bool { return queued(t, f) == 1 }, 20*time.Second, 5*time.Millisecond, "the stalled host's own waits")

	asked := calls(stalled)
	state, _, err := ticketPRStates{git: f.svc.gitRouter}.PRState(t.Context(), "acme@"+stalled.key(), "widgets", 7)
	require.NoError(t, err)
	assert.Equal(t, tickets.PRStateOpen, state)
	assert.Equal(t, asked, calls(stalled), "linking a pull request from its event, which GitHub's wait behind, asks no host")
}

// Pushes from around a rename wait for the host, and one after it must not pass them: the last to go out is what runs.
func TestGitHosts_PushesAroundARenameKeepTheirOrder(t *testing.T) {
	parallel(t)
	f, g := gitHostFixture(t)
	connectHost(t, f, g)
	require.NoError(t, f.svc.workspaceSvc.AddRepo(signedIn(uOwner), pGeneral, "acme@"+g.key(), "widgets", "", workspace.RepoRoleApp))
	path, secret := g.hook(t)
	handleNewest := func() {
		all := recordedEvents(t, f, gitprovider.TopicProviderEvent)
		require.NoError(t, f.svc.gitHostEvents.Handle(t.Context(), all[len(all)-1]))
	}
	push := func(name, sha string) {
		require.Equal(t, http.StatusOK, signedPush(f, path, secret, name, sha))
		handleNewest()
	}
	// A pull request that waits is no reason for a push to.
	body := `{"action":"opened","repository":{"id":1,"name":"widgets","owner":{"login":"acme"}},"pull_request":{"number":7,"title":"Widgets","state":"open"}}`
	require.Equal(t, http.StatusOK, hostDelivery(f, path, secret, "pull_request", body))
	handleNewest()
	push("widgets", "1")
	require.Len(t, recordedPushes(t, f), 1)

	push("widgets-2", "2")
	push("widgets", "3")
	require.Len(t, recordedPushes(t, f), 1)
	got := pushes(t, f)
	require.Len(t, got, 3)
	assert.Equal(t, []string{"1", "2", "3"}, []string{got[0].SHA, got[1].SHA, got[2].SHA})
	push("widgets", "4")
	assert.Len(t, recordedPushes(t, f), 4, "nothing waits any more")
}
