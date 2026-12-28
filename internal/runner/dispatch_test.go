package runner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// gatedTokens holds every clone-token lookup until release, the way GitHub's token exchange takes a moment.
type gatedTokens struct {
	asked   chan string
	release chan struct{}
	err     error
}

func (g gatedTokens) RepoToken(ctx context.Context, repo string) (CloneCredentials, error) {
	g.asked <- repo
	select {
	case <-g.release:
		return CloneCredentials{Token: "tok"}, g.err
	case <-ctx.Done():
		return CloneCredentials{}, ctx.Err()
	}
}

func waitingBuild(id string) DeployRequestedEvent {
	return DeployRequestedEvent{ID: id, Kind: RequestBuild, Repo: "acme/" + id, Ref: "main"}
}

// A runner drops the job it has for the next one it is sent, and a dropped build reports no result. Deploys that wait, or
// come while the first one's clone token is read or it runs, go to the one runner in turn; a request the bus delivers
// twice runs once.
func TestHandler_Dispatch_DeploysForOneRunner_RunOneByOneAndAllEnd(t *testing.T) {
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	tokens := gatedTokens{asked: make(chan string, 4), release: make(chan struct{})}
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.GitTokens = tokens })
	srv := serveRunners(t, h)
	request := func(id string) {
		require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, waitingBuild(id))}))
	}
	var running atomic.Int32
	letGo := make(chan struct{})
	started := make(chan string, 4)
	startTestClient(t, srv.URL, repo, &fakeExecutor{buildFn: func(ctx context.Context, req DeployRequestedEvent, send func(Frame)) {
		assert.Equal(t, int32(1), running.Add(1), "%s started beside another", req.ID)
		started <- req.ID
		<-letGo
		running.Add(-1)
		if assert.NoError(t, ctx.Err(), "%s was dropped for the next", req.ID) {
			send(Frame{Type: FrameDeployResult, ID: req.ID, Status: DeployStatusHealthy})
		}
	}})
	request("d-1")
	<-tokens.asked
	request("d-2")
	request("d-1")
	close(tokens.release)
	require.Equal(t, "d-1", <-started)
	request("d-3")
	request("d-1")
	close(letGo)

	eventually(t, 5*time.Second, func() bool { return len(statusEvents(t, bus)) == 3 })
	request("d-1")
	assert.Equal(t, []DeployStatusChangedEvent{{ID: "d-1", Status: DeployStatusHealthy}, {ID: "d-2", Status: DeployStatusHealthy}, {ID: "d-3", Status: DeployStatusHealthy}}, statusEvents(t, bus))
	assert.Empty(t, h.Queue())
}

// GitHub answers no clone token for one machine's build: a deploy for another machine, and one for a second idle runner
// of the same machine, go out meanwhile.
func TestHandler_Dispatch_ASlowCloneTokenHoldsUpOnlyItsOwnBuild(t *testing.T) {
	repo := newFakeRunnerRepo()
	tokens := gatedTokens{asked: make(chan string, 4), release: make(chan struct{})}
	h := newTestHandler(newFakeBus(), repo, func(c *HandlerConfig) { c.GitTokens = tokens })
	srv := serveRunners(t, h)
	connect := func(id, machine string) *websocket.Conn {
		conn, _, err := dialRunner(t.Context(), srv, repo.enrolled(id, id, machine), "?version=dev")
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
		return conn
	}
	request := func(req DeployRequestedEvent) {
		require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, req)}))
	}
	image := func(id, machine string) DeployRequestedEvent {
		return DeployRequestedEvent{ID: id, Kind: RequestDeploy, Service: "api", Image: "api:1", Target: machine}
	}
	connect("r-1", "prod")
	build := waitingBuild("d-build")
	build.Target = "prod"
	request(build)
	<-tokens.asked

	request(image("d-staging", "staging"))
	assert.Equal(t, "d-staging", readFrame(t, connect("r-staging", "staging"), 5*time.Second).ID)
	request(image("d-prod", "prod"))
	assert.Equal(t, "d-prod", readFrame(t, connect("r-2", "prod"), 5*time.Second).ID, "it leaves the build to the runner preparing it")
	assert.Empty(t, tokens.asked)
}

func TestHandler_Claim_ARunnerThatIsBusyOrGone_LeavesTheDeployInItsPlace(t *testing.T) {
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
			h.queue(DeployRequestedEvent{ID: "d-1"})
			h.queue(DeployRequestedEvent{ID: "d-later"})
			change(h, c)

			assert.False(t, h.claim(c, DeployRequestedEvent{ID: "d-1"}))
			h.dispatchPending(t.Context(), c)
			require.Len(t, h.Queue(), 2, "nothing goes to it")
			assert.Equal(t, "d-1", h.Queue()[0].ID)
		})
	}
}

// dialedConn is a live connection in h with no read loop, and the runner's end of it.
func dialedConn(t *testing.T, h *Handler) (*runnerConn, *websocket.Conn) {
	t.Helper()
	served := make(chan *websocket.Conn, 1)
	over := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if assert.NoError(t, err) {
			served <- conn
			<-over
			_ = conn.CloseNow() //nolint:errcheck // a close error says nothing about what the test checks
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(over) })
	peer, _, err := websocket.Dial(t.Context(), wsURL(srv), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = peer.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	c := newTestConn()
	c.ws, c.wake = <-served, make(chan struct{}, 1)
	h.conns[c.id] = c
	go h.dispatchOnWake(t.Context(), c)
	return c, peer
}

// The cancel takes the job while its assign frame waits its turn: sent after the runner's next one, that frame would
// replace it.
func TestHandler_Dispatch_AFrameWhoseJobWasCancelledIsNotSent(t *testing.T) {
	bus := newFakeBus()
	h := newTestHandler(bus, newFakeRunnerRepo())
	c, peer := dialedConn(t, h)
	req := DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "api:1"}
	h.queue(req)

	c.writeMu.Lock()
	var work sync.WaitGroup
	work.Go(func() { h.dispatchPending(t.Context(), c) })
	eventually(t, 5*time.Second, func() bool { return c.jobSnapshot() != nil })
	work.Go(func() { assert.NoError(t, h.Cancel(t.Context(), "d-1")) })
	eventually(t, 5*time.Second, func() bool { return c.jobSnapshot() == nil })
	c.writeMu.Unlock()
	work.Wait()

	assert.Equal(t, FrameCancel, readFrame(t, peer, 2*time.Second).Type, "the cancel is all the runner hears of it")
	assert.Empty(t, h.Queue())
	assert.Len(t, statusEvents(t, bus), 1)
}

// ctxBus refuses a publish whose context has ended, as the in-process bus may.
type ctxBus struct{ *fakeBus }

func (b ctxBus) Publish(ctx context.Context, topic string, payload any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return b.fakeBus.Publish(ctx, topic, payload)
}

func TestHandler_DeployEnd_IsPublishedOnceWhateverBringsIt(t *testing.T) {
	healthy := DeployStatusChangedEvent{ID: "d-1", Status: DeployStatusHealthy}
	cancelled := DeployStatusChangedEvent{ID: "d-1", Status: DeployStatusFailed, Error: DeployErrorCancelled}
	result := func(t *testing.T, h *Handler, c *runnerConn) {
		ended, cancel := context.WithCancel(t.Context())
		cancel()
		require.NoError(t, h.dispatchFrame(ended, c, Frame{Type: FrameDeployResult, ID: "d-1", Status: DeployStatusHealthy}), "the connection ending meanwhile loses nothing")
	}
	press := func(t *testing.T, h *Handler, _ *runnerConn) { require.NoError(t, h.Cancel(t.Context(), "d-1")) }
	for name, tt := range map[string]struct {
		steps []func(*testing.T, *Handler, *runnerConn)
		want  DeployStatusChangedEvent
	}{
		"a cancel just after it went live":     {steps: []func(*testing.T, *Handler, *runnerConn){result, press}, want: healthy},
		"a result just after it was cancelled": {steps: []func(*testing.T, *Handler, *runnerConn){press, result}, want: cancelled},
		"a cancel pressed twice":               {steps: []func(*testing.T, *Handler, *runnerConn){press, press}, want: cancelled},
	} {
		t.Run(name, func(t *testing.T) {
			bus := newFakeBus()
			h := newTestHandler(ctxBus{bus}, newFakeRunnerRepo())
			c, _ := dialedConn(t, h)
			c.setJob(&DeployRequestedEvent{ID: "d-1"}, time.Now())
			for _, step := range tt.steps {
				step(t, h, c)
			}
			assert.Equal(t, []DeployStatusChangedEvent{tt.want}, statusEvents(t, bus))
			assert.Nil(t, c.jobSnapshot())
		})
	}
}

func TestHandler_Cancel_EndsADeployWhoseEndNeverLanded(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	bus := newFakeBus()
	h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.Now = func() time.Time { return now } })
	require.NoError(t, h.endDeploy(t.Context(), DeployStatusChangedEvent{ID: "d-1", Status: DeployStatusHealthy}))
	now = now.Add(endedFor + time.Second)

	require.NoError(t, h.Cancel(t.Context(), "d-1"))
	assert.Len(t, statusEvents(t, bus), 2, "it is still pending a minute later, so its first end is lost")
}

// A heartbeat keeps the connection, so it never waits for GitHub: here one build's token never comes.
func TestHandler_Heartbeat_IsAnsweredWhileACloneTokenIsRead(t *testing.T) {
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	tokens := gatedTokens{asked: make(chan string, 4), release: make(chan struct{})}
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.GitTokens = tokens })
	h.queue(waitingBuild("d-1"))
	conn, _, err := dialRunner(t.Context(), serveRunners(t, h), repo.enrolled("r-1", "box", ""), "?version=dev")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
	<-tokens.asked

	for i := range 3 {
		require.NoError(t, conn.Write(t.Context(), websocket.MessageText, mustJSON(t, Frame{Type: FrameHeartbeat, TS: int64(i + 1)})))
	}
	eventually(t, 5*time.Second, func() bool { return len(bus.topicEvents(TopicRunnerHeartbeat)) == 3 })
	assert.Len(t, h.Queue(), 1, "the deploy shows as waiting until a runner has it")
}

// A token that could not be read is asked for again on the next heartbeat, and holds up no deploy behind it.
func TestHandler_Dispatch_ABuildWithoutATokenHoldsUpNoOtherDeployAndIsTriedAgain(t *testing.T) {
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	tokens := make(tokenAnswers, 4)
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.GitTokens = tokens })
	h.queue(waitingBuild("d-build"))
	h.queue(DeployRequestedEvent{ID: "d-image", Kind: RequestDeploy, Service: "api", Image: "api:1"})
	conn, _, err := dialRunner(t.Context(), serveRunners(t, h), repo.enrolled("r-1", "box", ""), "?version=dev")
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
	send := func(f Frame) { require.NoError(t, conn.Write(t.Context(), websocket.MessageText, mustJSON(t, f))) }

	tokens <- errors.New("github: 503")
	require.Equal(t, "d-image", readFrame(t, conn, 5*time.Second).ID)
	tokens <- errors.New("github: 503")
	send(Frame{Type: FrameDeployResult, ID: "d-image", Status: DeployStatusHealthy})
	eventually(t, 5*time.Second, func() bool { return len(tokens) == 0 })
	tokens <- nil
	send(Frame{Type: FrameHeartbeat, TS: 1})
	assert.Equal(t, "d-build", readFrame(t, conn, 5*time.Second).ID)
}

// tokenAnswers gives each clone-token lookup the next answer sent.
type tokenAnswers chan error

func (a tokenAnswers) RepoToken(ctx context.Context, _ string) (CloneCredentials, error) {
	select {
	case err := <-a:
		return CloneCredentials{Token: "tok"}, err
	case <-ctx.Done():
		return CloneCredentials{}, ctx.Err()
	}
}

func TestHandler_Dispatch_ADeployThatCannotBePreparedEndsAfterItsPatience(t *testing.T) {
	down := errors.New("github is down")
	for name, tt := range map[string]struct {
		broken func(*HandlerConfig)
		reason string
	}{
		"its clone token": {broken: func(c *HandlerConfig) { c.GitTokens = fakeGitTokens{err: down} }, reason: "GitHub gave no clone token"},
		"its environment": {broken: func(c *HandlerConfig) { c.Envs = &fakeEnvLookup{err: down} }, reason: "its environment could not be read"},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
			bus := newFakeBus()
			h := newTestHandler(bus, newFakeRunnerRepo(), tt.broken, func(c *HandlerConfig) { c.Now = func() time.Time { return now } })
			c := newTestConn()
			h.conns[c.id] = c
			require.NoError(t, h.handleRequest(t.Context(), eventbus.Event{Payload: mustJSON(t, waitingBuild("d-1"))}))
			tryFor := func(d time.Duration) {
				for ; d > 0; d -= time.Minute {
					h.dispatchPending(t.Context(), c)
					now = now.Add(time.Minute)
				}
			}
			tryFor(preparePatience)
			now = now.Add(time.Hour)
			h.dispatchPending(t.Context(), c)
			require.Len(t, h.Queue(), 1, "an outage may still pass, and an hour in which nothing was tried does not count")
			require.Empty(t, statusEvents(t, bus))

			tryFor(2 * time.Minute)
			assert.Empty(t, h.Queue())
			got := statusEvents(t, bus)
			require.Len(t, got, 1)
			assert.Equal(t, tt.reason, got[0].Error)
		})
	}
}

// The deploy's page shows its log, so the log says what a build without its clone token waits for: once, not with every try.
// A host that names a time is not asked before it, however long that is, and a wait is no failure until prepareLimit.
func TestHandler_Dispatch_ABuildSaysWhatItWaitsForAndKeepsToTheHostsRetryTime(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	bus := newFakeBus()
	tokens := make(tokenAnswers, 8)
	h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens, c.Now = tokens, func() time.Time { return now } })
	c := newTestConn()
	h.conns[c.id] = c
	h.queue(waitingBuild("d-1"))
	try := func(err error) {
		tokens <- err
		h.dispatchPending(t.Context(), c)
	}
	logged := func() []string {
		var out []string
		for _, ev := range bus.topicEvents(TopicDeployLog) {
			line := decodeEvent[DeployLogEvent](t, ev)
			assert.Equal(t, LogPhaseCheckout, line.Phase)
			out = append(out, line.Log)
		}
		return out
	}

	try(errors.New("github: 503"))
	try(errors.New("github: 503"))
	assert.Equal(t, []string{
		"Getting a clone token for acme/d-1.\n",
		"Not ready to deploy yet: GitHub gave no clone token.\nTrying again every few seconds.\n",
	}, logged())

	limited := &apperrs.RetryAfterError{Wait: time.Hour, Err: errors.New("github: rate limit")}
	try(limited)
	require.Len(t, logged(), 3)
	assert.Contains(t, logged()[2], "Trying again at 10:00:00 UTC.")
	now = now.Add(59 * time.Minute)
	try(nil)
	require.Len(t, tokens, 1, "asked before the time GitHub gave")
	require.NoError(t, <-tokens)

	for range 5 {
		now = now.Add(time.Hour)
		try(limited)
		require.Empty(t, tokens)
	}
	require.Len(t, h.Queue(), 1, "hours of a rate limit do not fail it")
	require.Empty(t, statusEvents(t, bus))
	now = now.Add(time.Hour)
	try(limited)
	assert.Empty(t, h.Queue())
	assert.Len(t, statusEvents(t, bus), 1, "a deploy that is never ready still ends")
}

// askEvery tries the queued build on every heartbeat for d, each time failing with what fail returns, and gives back what
// its log was told after the first line.
func askEvery(t *testing.T, d time.Duration, fail func() error) (*Handler, *fakeBus, []string) {
	t.Helper()
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	bus := newFakeBus()
	tokens := make(tokenAnswers, 1)
	h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens, c.Now = tokens, func() time.Time { return now } })
	c := newTestConn()
	h.conns[c.id] = c
	h.queue(waitingBuild("d-1"))
	for end := now.Add(d); now.Before(end); now = now.Add(10 * time.Second) {
		if len(tokens) == 0 {
			tokens <- fail()
		}
		h.dispatchPending(t.Context(), c)
	}
	var said []string
	for _, ev := range bus.topicEvents(TopicDeployLog)[1:] {
		said = append(said, decodeEvent[DeployLogEvent](t, ev).Log)
	}
	return h, bus, said
}

func TestHandler_Dispatch_AShortWaitTheHostNamesIsNoFailureAndIsSaidOnce(t *testing.T) {
	h, _, said := askEvery(t, time.Hour, func() error {
		return &apperrs.RetryAfterError{Wait: time.Minute, Err: errors.New("github: secondary rate limit")}
	})
	assert.Len(t, h.Queue(), 1)
	assert.Equal(t, []string{"Not ready to deploy yet: GitHub gave no clone token, and asked to wait.\nTrying again as soon as it allows.\n"}, said)
}

// The host may name any time, and this server's clock may be behind the host's.
func TestHandler_Dispatch_AWaitPastTheLimitEndsAtTheLimit(t *testing.T) {
	limited := func() error {
		return &apperrs.RetryAfterError{Wait: 72 * time.Hour, Err: errors.New("github: rate limit")}
	}
	h, _, said := askEvery(t, prepareLimit, limited)
	assert.Len(t, h.Queue(), 1)
	require.Len(t, said, 1)
	assert.Contains(t, said[0], "Trying again at 15:00:00 UTC.")
	h, bus, _ := askEvery(t, prepareLimit+time.Minute, limited)
	assert.Empty(t, h.Queue())
	assert.Len(t, statusEvents(t, bus), 1)
}

// A network error names this server's inner address, and another local port with every try.
func TestHandler_Dispatch_ANetworkErrorIsSaidByItsKind(t *testing.T) {
	port := 40000
	h, bus, said := askEvery(t, preparePatience+time.Minute, func() error {
		port++
		return &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 5), Port: port}, Err: errors.New("connection reset by peer")}
	})
	assert.Equal(t, []string{"Not ready to deploy yet: GitHub gave no clone token: it could not be reached.\nTrying again every few seconds.\n"}, said)
	assert.Empty(t, h.Queue())
	got := statusEvents(t, bus)
	require.Len(t, got, 1)
	assert.Equal(t, "GitHub gave no clone token: it could not be reached", got[0].Error)
}

// Whatever fails, nothing the deploy's readers get names an address or a path inside, from the first try to the end.
func TestHandler_Dispatch_NothingADeployShowsNamesAnInnerAddress(t *testing.T) {
	const host, path = "github.internal.example.com", "/api/v3/app/installations/7/access_tokens"
	reset := &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 5), Port: 40001}, Err: errors.New("connection reset by peer")}
	for name, cause := range map[string]error{
		"a reset":      reset,
		"no such host": &net.DNSError{Err: "no such host", Name: host, Server: "192.0.2.2:53"},
		"a timeout":    os.ErrDeadlineExceeded,
	} {
		sent := &url.Error{Op: "Post", URL: "https://" + host + path, Err: cause}
		for kind, err := range map[string]error{
			"retried":      apperrs.Retryable(fmt.Errorf("mint a token for installation 7: %w", sent)),
			"rate limited": &apperrs.RetryAfterError{Wait: time.Hour, Err: sent},
		} {
			t.Run(name+", "+kind, func(t *testing.T) {
				h, bus, _ := askEvery(t, prepareLimit+time.Hour, func() error { return err })
				require.Empty(t, h.Queue())
				var shown strings.Builder
				for _, topic := range []string{TopicDeployLog, TopicDeployStatusChanged, TopicDeployBuildCompleted} {
					for _, ev := range bus.topicEvents(topic) {
						shown.Write(ev.Payload)
					}
				}
				for _, inner := range []string{"192.0.2", host, "40001", "access_tokens"} {
					assert.NotContains(t, shown.String(), inner)
				}
			})
		}
	}
}

func TestWhyNotReady(t *testing.T) {
	for want, err := range map[string]error{
		"no token: no answer in time":                          context.DeadlineExceeded,
		"no token: this server may not connect to its address": fmt.Errorf("get token: %w", netguard.ErrRefused),
	} {
		assert.Equal(t, want, whyNotReady(&notReadyError{"no token", err}))
	}
	assert.Equal(t, "it could not be prepared", whyNotReady(errors.New("database is locked")))
	assert.Equal(t, "the stack was deleted", whyNotReady(apperrs.Fatal(errors.New("the stack was deleted"))))
}

func TestHandler_Cancel_WhileItsCloneTokenIsRead_LeavesNothingBehind(t *testing.T) {
	for name, answer := range map[string]error{"the token comes": nil, "the lookup fails": errors.New("github: 503"), "the lookup is refused": apperrs.ErrForbidden} {
		t.Run(name, func(t *testing.T) {
			bus := newFakeBus()
			tokens := gatedTokens{asked: make(chan string, 1), release: make(chan struct{}), err: answer}
			h := newTestHandler(bus, newFakeRunnerRepo(), func(c *HandlerConfig) { c.GitTokens = tokens })
			c := newTestConn()
			h.conns[c.id] = c
			h.queue(waitingBuild("d-1"))
			looked := make(chan struct{})
			go func() { defer close(looked); h.dispatchPending(t.Context(), c) }()

			<-tokens.asked
			require.NoError(t, h.Cancel(t.Context(), "d-1"))
			close(tokens.release)
			<-looked
			assert.Empty(t, h.Queue())
			assert.Nil(t, c.jobSnapshot())
			assert.Equal(t, []DeployStatusChangedEvent{{ID: "d-1", Status: DeployStatusFailed, Error: DeployErrorCancelled, OldServes: true}}, statusEvents(t, bus))
		})
	}
}

// joinRepo runs a hook around the nth read of a runner's record: admit does one for each connection, then join one.
type joinRepo struct {
	*fakeRunnerRepo
	reads         atomic.Int32
	before, after map[int32]func()
}

func (r *joinRepo) GetByID(ctx context.Context, id string) (*Runner, error) {
	n := r.reads.Add(1)
	if hook := r.before[n]; hook != nil {
		hook()
	}
	rn, err := r.fakeRunnerRepo.GetByID(ctx, id)
	if hook := r.after[n]; hook != nil {
		hook()
	}
	return rn, err
}

func TestHandler_ARunnerRemovedWhileItConnects_IsSentOffWithoutWork(t *testing.T) {
	for _, when := range []string{"before its record is read again", "after its record is read again"} {
		t.Run(when, func(t *testing.T) {
			repo := &joinRepo{fakeRunnerRepo: newFakeRunnerRepo()}
			cred := repo.enrolled("r-1", "prod-1", "prod")
			h := newTestHandler(newFakeBus(), repo, func(c *HandlerConfig) { c.Machines = repo.machines })
			remove := map[int32]func(){2: func() { // what Service.remove does
				assert.NoError(t, repo.Remove(context.Background(), "r-1", time.Now()))
				h.Uninstall(context.Background(), "r-1")
			}}
			repo.before = remove
			if when == "after its record is read again" {
				repo.before, repo.after = nil, remove
			}
			h.queue(DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "api:1", Target: "prod"})

			conn, _, err := dialRunner(t.Context(), serveRunners(t, h), cred, "?version=dev")
			require.NoError(t, err)
			defer func() { _ = conn.CloseNow() }() //nolint:errcheck // the server closes first; the second close errors
			assert.Equal(t, FrameUninstall, readFrame(t, conn, 2*time.Second).Type, "the first and only thing it hears")
			assert.Empty(t, h.Runners())
			assert.Len(t, h.Queue(), 1, "the deploy waits for a runner that is still there")
		})
	}
}

func TestHandler_AnOlderConnectionThatJoinsLate_LeavesTheNewerOneItsDeploy(t *testing.T) {
	checking, release := make(chan struct{}), make(chan struct{})
	repo := &joinRepo{fakeRunnerRepo: newFakeRunnerRepo(), before: map[int32]func(){2: func() { close(checking); <-release }}}
	bus := newFakeBus()
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.Machines = repo.machines })
	srv := serveRunners(t, h)
	cred := repo.enrolled("r-1", "box", "")
	older, _, err := dialRunner(t.Context(), srv, cred, "?version=dev")
	require.NoError(t, err)
	defer func() { _ = older.CloseNow() }() //nolint:errcheck // the server closes first; the second close errors
	<-checking
	h.queue(DeployRequestedEvent{ID: "d-1", Kind: RequestDeploy, Service: "api", Image: "api:1"})
	newer, _, err := dialRunner(t.Context(), srv, cred, "?version=dev")
	require.NoError(t, err)
	defer func() { _ = newer.CloseNow() }() //nolint:errcheck // a close error says nothing about what the test checks
	require.Equal(t, "d-1", readFrame(t, newer, 5*time.Second).ID)

	close(release)
	_, _, err = older.Read(t.Context())
	require.Equal(t, websocket.StatusGoingAway, websocket.CloseStatus(err))
	require.Len(t, h.Runners(), 1)
	assert.Equal(t, "d-1", h.Runners()[0].RunningJob.ID)
	assert.Empty(t, statusEvents(t, bus))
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
