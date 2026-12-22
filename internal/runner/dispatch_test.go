package runner

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// gatedTokens holds every clone-token lookup until release, the way GitHub's token exchange takes a moment.
type gatedTokens struct {
	asked   chan string
	release chan struct{}
}

func (g gatedTokens) RepoToken(ctx context.Context, repo string) (CloneCredentials, error) {
	g.asked <- repo
	select {
	case <-g.release:
		return CloneCredentials{Token: "tok"}, nil
	case <-ctx.Done():
		return CloneCredentials{}, ctx.Err()
	}
}

func waitingBuild(id string) DeployRequestedEvent {
	return DeployRequestedEvent{ID: id, Kind: RequestBuild, Repo: "acme/" + id, Ref: "main"}
}

// A runner drops the job it has for the next one it is sent, and a dropped build reports no result. Two deploys are
// handed to one idle runner while their clone tokens are read: the waiting one by its connect, the new one by its request.
func TestHandler_Dispatch_TwoDeploysForOneRunner_BothEnd(t *testing.T) {
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	tokens := gatedTokens{asked: make(chan string, 4), release: make(chan struct{})}
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.GitTokens = tokens })
	srv := serveRunners(t, h)
	request := func(id string) {
		assert.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, waitingBuild(id))}))
	}
	request("d-first")
	require.Len(t, h.Queue(), 1)

	var builds atomic.Int32
	startTestClient(t, srv.URL, repo, &fakeExecutor{buildFn: func(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
		if builds.Add(1) == 1 {
			assert.Eventually(t, func() bool { return ctx.Err() != nil || len(h.Queue()) == 1 }, 5*time.Second, 5*time.Millisecond)
		}
		if ctx.Err() != nil {
			send(Frame{Type: FrameBuildResult, ID: req.ID, Status: BuildStatusFailed, Error: "cancelled"})
			return
		}
		send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusHealthy})
	}})
	require.Equal(t, "acme/d-first", <-tokens.asked)
	second := make(chan struct{})
	go func() { defer close(second); request("d-second") }()
	require.Equal(t, "acme/d-second", <-tokens.asked, "the runner still shows no job, so the second deploy picks it too")
	close(tokens.release)
	<-second

	eventually(t, 5*time.Second, func() bool { return len(statusEvents(t, bus)) == 2 })
	assert.ElementsMatch(t, []DeployStatusChangedEvent{{ID: "d-first", Status: DeployStatusHealthy}, {ID: "d-second", Status: DeployStatusHealthy}}, statusEvents(t, bus))
	assert.Empty(t, h.Queue())
}

func TestHandler_Claim_ARunnerThatIsBusyOrGone_PutsTheDeployBackFirst(t *testing.T) {
	for name, change := range map[string]func(h *Handler, c *runnerConn){
		"running a deploy":        func(_ *Handler, c *runnerConn) { c.setJob(&DeployRequestedEvent{ID: "running"}, time.Time{}) },
		"running an upgrade":      func(_ *Handler, c *runnerConn) { c.setUpgrade("u-1") },
		"replaced by a reconnect": func(h *Handler, c *runnerConn) { h.conns[c.id] = newTestConn() },
		"removed":                 func(h *Handler, c *runnerConn) { delete(h.conns, c.id) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHandler(newFakeBus(), newFakeRunnerRepo())
			c := newTestConn()
			h.conns[c.id] = c
			h.queue(DeployRequestedEvent{ID: "d-later"})
			change(h, c)

			assert.False(t, h.claim(c, DeployRequestedEvent{ID: "d-1"}))
			require.Len(t, h.Queue(), 2)
			assert.Equal(t, "d-1", h.Queue()[0].ID)
			h.dispatchPending(t.Context(), c)
			assert.Len(t, h.Queue(), 2, "nothing goes to it")
		})
	}
}

// ctxBus refuses a publish whose context has ended, as the in-process bus may.
type ctxBus struct{ *fakeBus }

func (b ctxBus) Publish(ctx context.Context, topic string, payload any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return b.fakeBus.Publish(ctx, topic, payload)
}

func TestHandler_DeployResult_LandsBeforeTheNextDeployIsPreparedAndAfterItsConnectionEnded(t *testing.T) {
	for _, ended := range []bool{false, true} {
		bus := newFakeBus()
		tokens := gatedTokens{asked: make(chan string, 1), release: make(chan struct{})}
		h := newTestHandler(ctxBus{bus}, newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens = tokens })
		ctx, cancel := context.WithCancel(t.Context())
		c := newTestConn()
		c.setJob(&DeployRequestedEvent{ID: "d-done"}, time.Now())
		h.conns[c.id] = c
		h.queue(waitingBuild("d-next"))
		if ended {
			cancel()
		}

		done := make(chan error, 1)
		go func() {
			done <- h.dispatchFrame(ctx, c, Frame{Type: FrameDeployResult, ID: "d-done", Status: DeployStatusHealthy})
		}()
		<-tokens.asked
		assert.Equal(t, []DeployStatusChangedEvent{{ID: "d-done", Status: DeployStatusHealthy}}, statusEvents(t, bus), "connection ended: %v", ended)
		cancel()
		require.NoError(t, <-done)
		require.Len(t, h.Queue(), 1, "the next deploy waits for another runner")
	}
}

// A deploy can go back to the queue while its runner is idle; the next heartbeat hands it out.
func TestHandler_Heartbeat_HandsAWaitingDeployToItsIdleRunner(t *testing.T) {
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	repo.enrolled("r-1", "build-box", "")
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.GitTokens = fakeGitTokens{err: errors.New("github is down")} })
	c := newTestConn()
	h.conns[c.id] = c
	require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, waitingBuild("d-1"))}))
	require.Len(t, h.Queue(), 1)

	h.cfg.GitTokens = fakeGitTokens{err: apperrs.ErrForbidden}
	require.NoError(t, h.dispatchFrame(t.Context(), c, Frame{Type: FrameHeartbeat, TS: 1700000000}))
	assert.Empty(t, h.Queue())
	require.Len(t, statusEvents(t, bus), 1, "it was tried again, and this time refused for good")
}

// hookedRepo runs hook once inside the version write a connecting runner does, before or after the write.
type hookedRepo struct {
	*fakeRunnerRepo
	before, after func()
	once          sync.Once
}

func (r *hookedRepo) SetVersion(ctx context.Context, id, version string) error {
	if r.before != nil {
		r.once.Do(r.before)
	}
	err := r.fakeRunnerRepo.SetVersion(ctx, id, version)
	if r.after != nil {
		r.once.Do(r.after)
	}
	return err
}

func TestHandler_ARunnerRemovedWhileItConnects_IsSentOffWithoutWork(t *testing.T) {
	for _, when := range []string{"before its version is saved", "after its version is saved"} {
		t.Run(when, func(t *testing.T) {
			repo := &hookedRepo{fakeRunnerRepo: newFakeRunnerRepo()}
			cred := repo.enrolled("r-1", "prod-1", "prod")
			h := newTestHandler(newFakeBus(), repo, func(c *HandlerConfig) { c.Machines = repo.machines })
			remove := func() { // what Service.remove does
				assert.NoError(t, repo.Remove(context.Background(), "r-1", time.Now()))
				h.Uninstall(context.Background(), "r-1")
			}
			repo.before = remove
			if when == "after its version is saved" {
				repo.before, repo.after = nil, remove
			}
			h.queue(DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "api:1", Target: "prod"})
			srv := serveRunners(t, h)

			conn, _, err := dialRunner(t.Context(), srv, cred, "?version=dev")
			require.NoError(t, err)
			defer func() { _ = conn.CloseNow() }() //nolint:errcheck // the server closes first; the second close errors
			assert.Equal(t, FrameUninstall, readFrame(t, conn, 2*time.Second).Type, "the first and only thing it hears")
			assert.Empty(t, h.Runners())
			assert.Len(t, h.Queue(), 1, "the deploy waits for a runner that is still there")
			assert.Empty(t, h.joining)
		})
	}
}

func TestHandler_handleUpgradeRequest_ARunnerThatTookADeployMeanwhile_FailsTheUpgrade(t *testing.T) {
	upgrades := newFakeUpgradeRepo()
	require.NoError(t, upgrades.Create(t.Context(), &Upgrade{ID: "u-1", Status: UpgradeStatusPending}))
	bus := newFakeBus()
	h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.Upgrades = upgrades })
	c := &runnerConn{id: "instance-id", name: instanceRunnerName}
	c.setJob(&DeployRequestedEvent{ID: "d-1"}, time.Time{})
	h.conns[c.id] = c

	require.NoError(t, h.handleUpgradeRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, InstanceUpgradeRequestedEvent{ID: "u-1", Version: "v0.2.1"})}))

	assert.Equal(t, "d-1", c.jobSnapshot().ID, "the deploy goes on")
	assert.Empty(t, c.upgradeSnapshot())
	got, err := upgrades.GetByID(t.Context(), "u-1")
	require.NoError(t, err)
	assert.Equal(t, UpgradeStatusFailed, got.Status)
	assert.Equal(t, "instance runner is busy", got.Error)
	assert.Len(t, bus.topicEvents(TopicInstanceUpgradeChanged), 1)
}
