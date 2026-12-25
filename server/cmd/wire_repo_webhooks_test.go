package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/platform/turns"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

const testHookURL = "https://nexul.example/hooks/github"

// fakeHookHost records webhook calls; every other GitProvider method panics through the nil embed.
type fakeHookHost struct {
	gitprovider.GitProvider
	hooks   []gitprovider.Webhook
	listErr error
	created []gitprovider.WebhookConfig
	deleted []string
	updated []string
	calls   []string
	prs     map[int]*gitprovider.PR
	// repo is what the host says owner/name is now, which may be renamed; nil says it is gone.
	repo *gitprovider.Repo
}

func (f *fakeHookHost) GetRepo(context.Context, string, string) (*gitprovider.Repo, error) {
	f.calls = append(f.calls, "repo")
	if f.repo == nil {
		return nil, errors.New("not found")
	}
	return f.repo, nil
}

func (f *fakeHookHost) ListWebhooks(context.Context, string, string) ([]gitprovider.Webhook, error) {
	f.calls = append(f.calls, "list")
	return f.hooks, f.listErr
}

func (f *fakeHookHost) CreateWebhook(_ context.Context, _, _ string, cfg gitprovider.WebhookConfig) (string, error) {
	f.calls = append(f.calls, "create")
	f.created = append(f.created, cfg)
	return "1", nil
}

func (f *fakeHookHost) UpdateWebhook(_ context.Context, _, _, id string) error {
	f.calls = append(f.calls, "update")
	f.updated = append(f.updated, id)
	return nil
}

func (f *fakeHookHost) DeleteWebhook(_ context.Context, _, _, id string) error {
	f.calls = append(f.calls, "delete")
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeHookHost) GetPR(_ context.Context, _, _ string, number int) (*gitprovider.PR, error) {
	f.calls = append(f.calls, "get")
	pr, ok := f.prs[number]
	if !ok {
		return nil, errors.New("not found")
	}
	return pr, nil
}

// fakePublisher records published topics in order, failing every publish when err is set.
type fakePublisher struct {
	topics []string
	events []gitprovider.PREvent
	err    error
}

func (f *fakePublisher) Publish(_ context.Context, topic string, payload any) error {
	if f.err != nil {
		return f.err
	}
	f.topics = append(f.topics, topic)
	ev, ok := payload.(gitprovider.PREvent)
	if pushed, is := payload.(gitprovider.PRSynchronizedEvent); !ok && is {
		ev = gitprovider.PREvent{Owner: pushed.Owner, Repo: pushed.Repo, PR: pushed.PR}
	}
	f.events = append(f.events, ev)
	return nil
}

func newTestRepoWebhooks(host *fakeHookHost, instanceURL string) repoWebhooks {
	return repoWebhooks{
		git:         host,
		instanceURL: func(context.Context) (string, error) { return instanceURL, nil },
		secret:      "derived",
		openPRs:     func(context.Context, string, string) ([]int, error) { return nil, nil },
		bus:         &fakePublisher{},
		turns:       &turns.Turns{},
	}
}

func TestRepoWebhooksCatchUp(t *testing.T) {
	t.Parallel()
	merged := &gitprovider.PR{Number: 1, State: gitprovider.PRStateClosed, Merged: true}
	closed := &gitprovider.PR{Number: 2, State: gitprovider.PRStateClosed}
	open := &gitprovider.PR{Number: 3, State: gitprovider.PRStateOpen}
	tests := []struct {
		name       string
		open       []int
		openErr    error
		prs        map[int]*gitprovider.PR
		publishErr error
		wantErr    bool
		wantTopics []string
	}{
		{"merged and closed PRs publish their outcome, open ones their head", []int{1, 2, 3},
			nil, map[int]*gitprovider.PR{1: merged, 2: closed, 3: open}, nil, false,
			[]string{gitprovider.TopicPRMerged, gitprovider.TopicPRClosed, gitprovider.TopicPRSynchronized}},
		{"one unreadable PR still lets the rest catch up", []int{9, 1},
			nil, map[int]*gitprovider.PR{1: merged}, nil, true, []string{gitprovider.TopicPRMerged}},
		{"nothing linked open asks the provider nothing", nil, nil, nil, nil, false, nil},
		{"listing failure asks the provider nothing", nil, errors.New("db"), nil, nil, true, nil},
		{"publish failure is reported", []int{1}, nil, map[int]*gitprovider.PR{1: merged}, errors.New("bus"), true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host := &fakeHookHost{prs: tt.prs}
			pub := &fakePublisher{err: tt.publishErr}
			h := newTestRepoWebhooks(host, "https://nexul.example")
			h.openPRs = func(_ context.Context, owner, name string) ([]int, error) {
				assert.Equal(t, "acme/app", owner+"/"+name)
				return tt.open, tt.openErr
			}
			h.bus = pub

			err := h.catchUp(t.Context(), "acme", "app")
			if tt.wantErr {
				require.Error(t, err)
			}
			if !tt.wantErr {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantTopics, pub.topics)
			assert.Len(t, host.calls, len(tt.open))
			for _, ev := range pub.events {
				assert.Equal(t, "acme", ev.Owner)
				assert.Equal(t, "app", ev.Repo)
			}
		})
	}
}

func TestRepoWebhooksEnsure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		instanceURL string
		host        *fakeHookHost
		wantErr     bool
		wantCreated []gitprovider.WebhookConfig
		wantUpdated []string
	}{
		{"no hook yet registers one", "https://nexul.example/", &fakeHookHost{},
			false, []gitprovider.WebhookConfig{{URL: testHookURL, Secret: "derived"}}, nil},
		{"own hook already there is left alone", "https://nexul.example",
			&fakeHookHost{hooks: []gitprovider.Webhook{{ID: "7", URL: testHookURL}}}, false, nil, nil},
		{"another instance's hook does not count", "https://nexul.example",
			&fakeHookHost{hooks: []gitprovider.Webhook{{ID: "8", URL: "https://staging.example/hooks/github"}}},
			false, []gitprovider.WebhookConfig{{URL: testHookURL, Secret: "derived"}}, nil},
		{"unset instance url registers nothing", "", &fakeHookHost{}, true, nil, nil},
		{"list failure registers nothing", "https://nexul.example", &fakeHookHost{listErr: errors.New("forbidden")}, true, nil, nil},
		{"own hook missing an event is brought up to date", "https://nexul.example",
			&fakeHookHost{hooks: []gitprovider.Webhook{{ID: "7", URL: testHookURL, Stale: true}}}, false, nil, []string{"7"}},
		{"another instance's stale hook is left alone", "https://nexul.example",
			&fakeHookHost{hooks: []gitprovider.Webhook{{ID: "8", URL: "https://staging.example/hooks/github", Stale: true}, {ID: "7", URL: testHookURL}}},
			false, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newTestRepoWebhooks(tt.host, tt.instanceURL).ensure(t.Context(), "acme", "app")
			if tt.wantErr {
				require.Error(t, err)
			}
			if !tt.wantErr {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantCreated, tt.host.created)
			assert.Equal(t, tt.wantUpdated, tt.host.updated)
		})
	}
}

func TestRepoWebhooksRemove_DeletesOnlyThisInstancesHook(t *testing.T) {
	t.Parallel()
	host := &fakeHookHost{hooks: []gitprovider.Webhook{
		{ID: "7", URL: testHookURL},
		{ID: "8", URL: "https://staging.example/hooks/github"},
	}}
	require.NoError(t, newTestRepoWebhooks(host, "https://nexul.example").remove(t.Context(), "acme", "app"))
	assert.Equal(t, []string{"7"}, host.deleted)
}

// fakeProjectRepos records attach and detach into the shared call log, so ordering against the host is visible.
type fakeProjectRepos struct {
	workspace.Repo
	addErr error
	calls  *[]string
}

func (f fakeProjectRepos) AddRepo(context.Context, string, workspace.RepoRef, ...eventbus.OutboxEvent) error {
	*f.calls = append(*f.calls, "attach")
	return f.addErr
}

func (f fakeProjectRepos) RemoveRepo(context.Context, string, string, ...eventbus.OutboxEvent) error {
	*f.calls = append(*f.calls, "detach")
	return nil
}

func TestHookedProjects_AddRepo_WebhookFailureStillAttaches(t *testing.T) {
	t.Parallel()
	host := &fakeHookHost{listErr: errors.New("forbidden")}
	p := hookedProjects{Repo: fakeProjectRepos{calls: &host.calls}, hooks: newTestRepoWebhooks(host, "https://nexul.example")}

	require.NoError(t, p.AddRepo(t.Context(), "p1", workspace.RepoRef{Owner: "acme", Name: "app", ConnectorID: githubConnectorID}))
	assert.Equal(t, []string{"repo", "attach", "list"}, host.calls)
}

func TestHookedProjects_AddRepo_CatchesUpAfterRegistering(t *testing.T) {
	t.Parallel()
	host := &fakeHookHost{prs: map[int]*gitprovider.PR{4: {Number: 4, State: gitprovider.PRStateClosed, Merged: true}}}
	hooks := newTestRepoWebhooks(host, "https://nexul.example")
	hooks.openPRs = func(context.Context, string, string) ([]int, error) { return []int{4}, nil }
	p := hookedProjects{Repo: fakeProjectRepos{calls: &host.calls}, hooks: hooks}

	require.NoError(t, p.AddRepo(t.Context(), "p1", workspace.RepoRef{Owner: "acme", Name: "app"}))
	assert.Equal(t, []string{"attach", "list", "create", "get"}, host.calls)
	assert.Equal(t, []string{gitprovider.TopicPRMerged}, hooks.bus.(*fakePublisher).topics)
}

func TestHookedProjects_AddRepo_StoresTheHostsRepositoryID(t *testing.T) {
	t.Parallel()
	store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	now := time.Now()
	require.NoError(t, store.Projects.Create(t.Context(), &workspace.Project{ID: "p1", Name: "Acme", Prefix: "ACM", WorkspaceID: wsDefault, CreatedAt: now, UpdatedAt: now}))
	host := &fakeHookHost{repo: &gitprovider.Repo{ID: 42, Owner: "acme", Name: "web"}}
	p := hookedProjects{Repo: store.Projects, hooks: newTestRepoWebhooks(host, "https://nexul.example")}

	require.NoError(t, p.AddRepo(t.Context(), "p1", workspace.RepoRef{Owner: "acme", Name: "app", ConnectorID: githubConnectorID, Role: workspace.RepoRoleApp}))

	ref, err := store.Projects.GetRepoByGitHubID(t.Context(), 42)
	require.NoError(t, err)
	assert.Equal(t, "acme/app", ref.Owner+"/"+ref.Name, "the host already calls it acme/web; the next delivery renames it")
}

func TestHookedProjects_AddRepo_FailedAttachRegistersNothing(t *testing.T) {
	t.Parallel()
	host := &fakeHookHost{}
	p := hookedProjects{Repo: fakeProjectRepos{addErr: errors.New("conflict"), calls: &host.calls}, hooks: newTestRepoWebhooks(host, "https://nexul.example")}

	require.Error(t, p.AddRepo(t.Context(), "p1", workspace.RepoRef{Owner: "acme", Name: "app", ConnectorID: githubConnectorID}))
	assert.Equal(t, []string{"repo", "attach"}, host.calls)
}

func TestHookedProjects_RemoveRepo_DeletesTheHookBeforeDetaching(t *testing.T) {
	t.Parallel()
	host := &fakeHookHost{hooks: []gitprovider.Webhook{{ID: "7", URL: testHookURL}}}
	p := hookedProjects{Repo: fakeProjectRepos{calls: &host.calls}, hooks: newTestRepoWebhooks(host, "https://nexul.example")}

	require.NoError(t, p.RemoveRepo(t.Context(), "acme", "app"))
	assert.Equal(t, []string{"list", "delete", "detach"}, host.calls)
}

// meanwhileHost has something happen while the host is asked for a repository's webhooks, and answers no request that is gone.
type meanwhileHost struct {
	*fakeHookHost
	once func()
}

func (h *meanwhileHost) ListWebhooks(ctx context.Context, owner, name string) ([]gitprovider.Webhook, error) {
	if once := h.once; once != nil {
		h.once = nil
		done := make(chan struct{})
		go func() { defer close(done); once() }()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return h.fakeHookHost.ListWebhooks(ctx, owner, name)
}

func (h *meanwhileHost) CreateWebhook(ctx context.Context, owner, name string, cfg gitprovider.WebhookConfig) (string, error) {
	id, err := h.fakeHookHost.CreateWebhook(ctx, owner, name, cfg)
	h.hooks = append(h.hooks, gitprovider.Webhook{ID: id, URL: cfg.URL})
	return id, err
}

func (h *meanwhileHost) DeleteWebhook(ctx context.Context, owner, name, id string) error {
	h.hooks = slices.DeleteFunc(slices.Clone(h.hooks), func(hook gitprovider.Webhook) bool { return hook.ID == id })
	return h.fakeHookHost.DeleteWebhook(ctx, owner, name, id)
}

// storedProjects is the attach and detach path over a real store, whose project p1 has no repository yet.
func storedProjects(t *testing.T) (hookedProjects, *meanwhileHost) {
	t.Helper()
	store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	now := time.Now()
	require.NoError(t, store.Projects.Create(t.Context(), &workspace.Project{ID: "p1", Name: "Acme", Prefix: "ACM", WorkspaceID: wsDefault, CreatedAt: now, UpdatedAt: now}))
	host := &meanwhileHost{fakeHookHost: &fakeHookHost{}}
	hooks := newTestRepoWebhooks(host.fakeHookHost, "https://nexul.example")
	hooks.git, hooks.attached = host, store.Projects
	return hookedProjects{Repo: store.Projects, hooks: hooks}, host
}

var acmeApp = workspace.RepoRef{Owner: "acme", Name: "app", ConnectorID: githubConnectorID, Role: workspace.RepoRoleApp}

// Without its webhook an attached repository deploys no push, until the next start of the server registers it.
func TestHookedProjects_ThePageIsClosedMeanwhile_TheWebhookFollowsTheRepository(t *testing.T) {
	t.Parallel()
	p, host := storedProjects(t)
	ctx, leave := context.WithCancel(t.Context())
	host.once = leave
	require.NoError(t, p.AddRepo(ctx, "p1", acmeApp))
	assert.Len(t, host.hooks, 1, "attached with its webhook")

	ctx, leave = context.WithCancel(t.Context())
	host.once = leave
	require.NoError(t, p.RemoveRepo(ctx, "acme", "app"))
	assert.Empty(t, host.hooks)
	_, err := p.GetRepoByFullName(t.Context(), "acme", "app")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "detached with its webhook")
}

func TestHookedProjects_DetachedWhileItsWebhookIsMade_LeavesNoWebhook(t *testing.T) {
	t.Parallel()
	p, host := storedProjects(t)
	detached := make(chan error, 1)
	host.once = func() { detached <- p.RemoveRepo(t.Context(), "acme", "app") }
	require.NoError(t, p.AddRepo(t.Context(), "p1", acmeApp))
	require.NoError(t, <-detached)
	assert.Empty(t, host.hooks)

	p.hooks.track(t.Context(), "acme", "app", slog.New(slog.DiscardHandler))
	assert.Empty(t, host.hooks, "a start that listed it before it was detached makes none either")
}

func TestTicketPRStates_MapsTheHostsAnswer(t *testing.T) {
	t.Parallel()
	host := &fakeHookHost{prs: map[int]*gitprovider.PR{
		1: {State: gitprovider.PRStateClosed, Merged: true, HeadSHA: "abc"},
		2: {State: gitprovider.PRStateClosed, HeadSHA: "abc"},
		3: {State: gitprovider.PRStateOpen, HeadSHA: "abc"},
	}}
	states := ticketPRStates{git: host}
	for number, want := range map[int]tickets.PRState{1: tickets.PRStateMerged, 2: tickets.PRStateClosed, 3: tickets.PRStateOpen} {
		got, head, err := states.PRState(t.Context(), "acme", "app", number)
		require.NoError(t, err)
		assert.Equal(t, want, got, "pr %d", number)
		assert.Equal(t, "abc", head, "pr %d", number)
	}
	_, _, err := states.PRState(t.Context(), "acme", "app", 9)
	require.Error(t, err)
}

// awayHost never answers for a connected host's repository until GitHub's was asked for.
type awayHost struct {
	gitprovider.GitProvider
	asked chan struct{}
}

func (h awayHost) GetRepo(ctx context.Context, owner, _ string) (*gitprovider.Repo, error) {
	if owner == "acme" {
		close(h.asked)
		return nil, errors.New("not found")
	}
	select {
	case <-h.asked:
		return nil, errors.New("git.example.com could not be reached")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (awayHost) ListWebhooks(context.Context, string, string) ([]gitprovider.Webhook, error) {
	return nil, errors.New("not reached")
}

func TestEnsureAll_AHostThatIsAwayHoldsUpNoOther(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), loopWait)
	defer cancel()
	hooks := newTestRepoWebhooks(nil, "https://nexul.example")
	hooks.git, hooks.repos = awayHost{asked: make(chan struct{})}, noMatches{}
	hooks.ensureAll(ctx, func(context.Context) ([]workspace.RepoRef, error) {
		return []workspace.RepoRef{{Owner: "acme@git.example.com", Name: "api", ConnectorID: "gitea"}, {Owner: "acme", Name: "api", ConnectorID: "github"}}, nil
	}, slog.New(slog.DiscardHandler))
	require.NoError(t, ctx.Err(), "GitHub's repository waited for the host that is away")
}

type noMatches struct{}

func (noMatches) MatchDeliveredRepo(context.Context, int64, string, string, string, string) error {
	return nil
}
