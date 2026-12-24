package deploy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

const copyMachine = "10.0.0.1:22"

// copyRoutes is the machine's proxy gateway's hostnames.
type copyRoutes struct{ routes []deploy.RequestRoute }

func (r *copyRoutes) Routes(context.Context) ([]deploy.RequestRoute, error) { return r.routes, nil }

func (*copyRoutes) TunnelCounts(context.Context, string, []string, time.Time, time.Time) ([]deploy.HostMinute, error) {
	return nil, nil
}

// fakeSleeper stands in for a machine's runner: it answers each stop and start with fail, on the test's say.
type fakeSleeper struct {
	asked  chan string
	fail   chan error
	tooOld bool
}

func (f *fakeSleeper) CanSleepOn(string) bool { return !f.tooOld }

func (f *fakeSleeper) SleepStack(_ context.Context, _, slug, _ string) error {
	f.asked <- "sleep " + slug
	return <-f.fail
}

func (f *fakeSleeper) WakeStack(_ context.Context, _, slug, _, _ string, upstreams []string) error {
	f.asked <- "wake " + slug + " " + strings.Join(upstreams, ",")
	return <-f.fail
}

// sleepRig is the base stack svc-1, whose feature/* copies sleep after 30 minutes, and its copy for feature/x, reached at
// x.example.com, on a clock the test moves.
type sleepRig struct {
	store  *storage.Store
	svc    *deploy.Service
	routes *copyRoutes
	runner *fakeSleeper
	probed int
	// partial is that the machine has a proxy that does not answer.
	partial bool
	now     time.Time
}

func newSleepRig(t *testing.T) *sleepRig {
	t.Helper()
	return newSleepRigOn(t, openStore(t))
}

func newSleepRigOn(t *testing.T, store *storage.Store) *sleepRig {
	t.Helper()
	base := seedStack(t, store)
	base.BranchDeployRules = []deploy.BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "web", SleepAfterMinutes: 30}}
	base.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "api"}
	require.NoError(t, store.Stacks.Update(t.Context(), base))
	copied := *base
	copied.ID, copied.Name, copied.Slug, copied.DerivedFrom, copied.Branch, copied.BranchDeployRules = "copy-1", "api-x", "api-x", "svc-1", "feature/x", nil
	require.NoError(t, store.Stacks.Create(t.Context(), &copied))
	for _, c := range []deploy.Container{{ID: "c-base", StackID: "svc-1"}, {ID: "c-copy", StackID: "copy-1"}} {
		c.Name, c.ContainerName = "web", c.StackID+"-web-1"
		require.NoError(t, store.Services.Create(t.Context(), &c))
	}
	rig := &sleepRig{
		store: store, now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), runner: &fakeSleeper{asked: make(chan string, 4), fail: make(chan error, 4)},
		routes: &copyRoutes{routes: []deploy.RequestRoute{
			{Router: "nexul-e-base", Hostname: "api.example.com", ContainerID: "c-base", Port: 80, Machine: copyMachine},
			{Router: "nexul-e-copy", Hostname: "x.example.com", ContainerID: "c-copy", Port: 80, Machine: copyMachine},
		}},
	}
	rig.svc = newService(t, store)
	deploy.SetClock(rig.svc, func() time.Time { return rig.now })
	rig.svc.SetRequestCounts(rig.routes, store.RequestMinutes)
	rig.svc.SetChecks(store.StackChecks, func(context.Context, string) deploy.ProbeResult {
		rig.probed++
		return deploy.ProbeResult{Status: deploy.CheckDown, Code: 503}
	}, func(context.Context) (string, error) { return "https://nexul.example.com", nil })
	rig.svc.SetOutageRepo(store.Outages)
	rig.svc.SetSleep(store.StackSleep, rig.runner, func(context.Context, string) error { return nil })
	return rig
}

// report is one request report of the machine, with a request to each router named.
func (r *sleepRig) report(t *testing.T, routers ...string) {
	t.Helper()
	counts := make([]map[string]any, 0, len(routers))
	for _, name := range routers {
		counts = append(counts, map[string]any{"router": name + "@file", "requests": 1})
	}
	ev := busEvent(t, deploy.TopicRunnerRequestCounts, map[string]any{"machine": copyMachine, "counts": counts, "partial": r.partial})
	require.NoError(t, r.svc.HandleRequestCounts(t.Context(), ev))
}

// quiet reports no requests every 30 seconds for d.
func (r *sleepRig) quiet(t *testing.T, d time.Duration) {
	t.Helper()
	for end := r.now.Add(d); r.now.Before(end); {
		r.now = r.now.Add(30 * time.Second)
		r.report(t)
	}
}

func (r *sleepRig) sleepOf(t *testing.T, id string) *deploy.StackSleep {
	t.Helper()
	stack, err := r.svc.GetStack(t.Context(), id)
	require.NoError(t, err)
	st, err := r.svc.SleepOf(t.Context(), stack)
	require.NoError(t, err)
	return st
}

func (r *sleepRig) nothingAsked(t *testing.T) {
	t.Helper()
	select {
	case got := <-r.runner.asked:
		t.Fatalf("the runner was asked to %s", got)
	default:
	}
}

// settled waits until the runner's answer has been taken, whatever it was.
func (r *sleepRig) settled(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool { return len(r.runner.fail) == 0 }, 30*time.Second, time.Millisecond)
	r.svc.WaitForSleeps()
}

// fallAsleep leaves the copy idle until it is stopped.
func (r *sleepRig) fallAsleep(t *testing.T) {
	t.Helper()
	r.runner.fail <- nil
	r.quiet(t, 31*time.Minute)
	assert.Equal(t, "sleep api-x", <-r.runner.asked)
	require.True(t, r.sleepOf(t, "copy-1").Asleep)
}

func TestSleep_RulesRefuseWhatCannotSleep(t *testing.T) {
	rule := func(change func(*deploy.BranchDeployRule)) error {
		r := deploy.BranchDeployRule{Pattern: "feature/*", DockerNetwork: "web", SleepAfterMinutes: 30}
		change(&r)
		return r.Validate()
	}
	require.NoError(t, rule(func(*deploy.BranchDeployRule) {}))
	assert.ErrorContains(t, rule(func(r *deploy.BranchDeployRule) { r.Pattern = "main" }), "deploys the stack itself, which never sleeps")
	assert.ErrorContains(t, rule(func(r *deploy.BranchDeployRule) { r.SleepAfterMinutes = 5 }), "between 15 minutes and 7 days")
	assert.ErrorContains(t, rule(func(r *deploy.BranchDeployRule) { r.SleepAfterMinutes = -1 }), "between 15 minutes and 7 days")
}

// TestSleep_AnIdleCopyStopsAndItsNextRequestStartsIt also holds that the base stack, as idle as its copy, is left alone.
func TestSleep_AnIdleCopyStopsAndItsNextRequestStartsIt(t *testing.T) {
	rig := newSleepRig(t)
	rig.quiet(t, 20*time.Minute)
	rig.report(t, "nexul-e-copy")
	rig.quiet(t, 29*time.Minute)
	rig.nothingAsked(t)
	rig.fallAsleep(t)
	assert.Nil(t, rig.sleepOf(t, "svc-1"))
	assert.True(t, outboxTopics(t, rig.store)[deploy.TopicStackSlept])

	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	mux := httpx.NewServeMux()
	mux.Handle(deploy.AsleepPath+"{container}", deploy.NewAsleepHandler(rig.svc, publicweb.NewGate(), log).Routes())
	page := func(method, accept string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), method, deploy.AsleepPath+"c-copy", http.NoBody)
		req.Header.Set("Accept", accept)
		logging.Observe(log, mux).ServeHTTP(w, req)
		return w
	}
	for range 3 {
		w := page(http.MethodGet, "text/html")
		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.Contains(t, w.Body.String(), "This preview is starting")
		assert.Contains(t, w.Body.String(), `http-equiv="refresh"`)
	}
	sent := page(http.MethodPost, "text/html").Body.String()
	assert.Contains(t, sent, "What you sent was not delivered")
	assert.NotContains(t, sent, `http-equiv="refresh"`, "a reload would lose what was sent without a word")
	api := page(http.MethodPost, "application/json")
	assert.Equal(t, []string{"2", "text/plain; charset=utf-8"}, []string{api.Header().Get("Retry-After"), api.Header().Get("Content-Type")})
	assert.NotContains(t, logs.String(), "http request failed", "a copy that is waking is no failure")

	assert.Equal(t, "wake api-x copy-1-web-1:80", <-rig.runner.asked)
	rig.nothingAsked(t)
	rig.runner.fail <- nil
	require.Eventually(t, func() bool { return !rig.sleepOf(t, "copy-1").Asleep }, 30*time.Second, time.Millisecond)
	assert.True(t, outboxTopics(t, rig.store)[deploy.TopicStackWoke])
	rig.quiet(t, 29*time.Minute)
	rig.nothingAsked(t)
}

// TestSleep_WhatKeepsACopyAwake: each of these would leave it stopped with nothing Nexul sees to start it.
func TestSleep_WhatKeepsACopyAwake(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*testing.T, *sleepRig)
		why    string
	}{
		"a tunnel gateway": {func(_ *testing.T, r *sleepRig) { r.routes.routes[1].Tunnel = true }, "only a proxy gateway"},
		"no hostname":      {func(_ *testing.T, r *sleepRig) { r.routes.routes = r.routes.routes[:1] }, "no hostname"},
		"a port on the machine": {func(t *testing.T, r *sleepRig) {
			require.NoError(t, r.store.Services.Upsert(t.Context(), &deploy.Container{ID: "c-copy", StackID: "copy-1", Name: "web", Ports: []string{"8080:80/tcp"}}))
		}, "publishes a port"},
		"an older runner": {func(_ *testing.T, r *sleepRig) { r.runner.tooOld = true }, "an older one updates itself"},
		"a deploy at work": {func(t *testing.T, r *sleepRig) {
			_, err := r.svc.Deploy(t.Context(), deploy.DeployRequest{StackID: "copy-1", Image: "acme/api:1"})
			require.NoError(t, err)
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newSleepRig(t)
			tc.change(t, rig)
			rig.quiet(t, 2*time.Hour)
			rig.nothingAsked(t)
			st := rig.sleepOf(t, "copy-1")
			assert.False(t, st.Asleep)
			assert.Contains(t, st.Unavailable, tc.why)
		})
	}
}

// TestSleep_TimeNobodyCountedIsNotIdle: what came while the server or the runner was away was never counted, so the idle time
// starts with the reports.
func TestSleep_TimeNobodyCountedIsNotIdle(t *testing.T) {
	rig := newSleepRig(t)
	rig.quiet(t, time.Minute)
	rig.now = rig.now.Add(3 * time.Hour)
	rig.quiet(t, 25*time.Minute)
	rig.nothingAsked(t)
	assert.False(t, rig.sleepOf(t, "copy-1").Asleep)

	jobs := &fakeJobRunner{}
	rig.svc.SetJobs(rig.store.StackJobs, jobs)
	rig.now = time.Date(2026, 12, 10, 13, 59, 50, 0, time.UTC)
	_, err := rig.svc.CreateJob(t.Context(), "copy-1", deploy.JobInput{Cron: ptr("0 * * * *"), Service: ptr("web"), Command: ptr("true"), Enabled: on()})
	require.NoError(t, err)
	rig.now = rig.now.Add(15 * time.Second)
	_, err = rig.svc.RunDueJobs(t.Context())
	require.NoError(t, err)
	assert.Len(t, jobs.sent, 1, "nor does its job skip a time for it")
}

// TestSleep_ACountThatLeavesAProxyOutPutsNobodyToSleep: the copy's own gateway may be the one that did not answer.
func TestSleep_ACountThatLeavesAProxyOutPutsNobodyToSleep(t *testing.T) {
	rig := newSleepRig(t)
	rig.partial = true
	rig.quiet(t, 2*time.Hour)
	rig.nothingAsked(t)
	assert.Contains(t, rig.sleepOf(t, "copy-1").Unavailable, "does not say what it was asked for")
	rig.partial = false
	rig.quiet(t, 29*time.Minute)
	rig.nothingAsked(t)
	rig.fallAsleep(t)
}

// brokenSleeps fails to say which copies there are.
type brokenSleeps struct{ deploy.SleepRepo }

func (brokenSleeps) CopiesOn(context.Context, string) ([]deploy.CopyState, error) {
	return nil, errors.New("database is locked")
}

// TestSleep_AFailedLookCountsNoRequestTwice: the bus gives a report whose handling failed again, and the counts add up.
func TestSleep_AFailedLookCountsNoRequestTwice(t *testing.T) {
	rig := newSleepRig(t)
	copied, err := rig.store.Stacks.GetByID(t.Context(), "copy-1")
	require.NoError(t, err)
	copied.ErrorRate = deploy.ErrorRateRule{Enabled: true}.WithDefaults()
	require.NoError(t, rig.store.Stacks.Update(t.Context(), copied))
	rig.svc.SetSleep(brokenSleeps{rig.store.StackSleep}, rig.runner, func(context.Context, string) error { return nil })
	rig.report(t, "nexul-e-copy")
	window, err := rig.svc.RequestWindow(t.Context(), copied)
	require.NoError(t, err)
	assert.EqualValues(t, 1, *window.Requests[len(window.Requests)-1])
}

func TestSleep_ChecksAndJobsNeitherKeepACopyAwakeNorFail(t *testing.T) {
	rig := newSleepRig(t)
	jobs := &fakeJobRunner{}
	rig.svc.SetJobs(rig.store.StackJobs, jobs)
	_, err := rig.svc.CreateJob(t.Context(), "copy-1", deploy.JobInput{Cron: ptr("*/5 * * * *"), Service: ptr("web"), Command: ptr("true"), Enabled: on()})
	require.NoError(t, err)
	_, err = rig.svc.CreateCheck(t.Context(), "copy-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("x.example.com"), Enabled: on()})
	require.NoError(t, err)
	beat, err := rig.svc.CreateCheck(t.Context(), "copy-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat, Enabled: on()})
	require.NoError(t, err)
	require.NoError(t, rig.svc.RecordHeartbeat(t.Context(), strings.TrimPrefix(beat.PingURL, "https://nexul.example.com/api/heartbeats/")))

	rig.report(t, "nexul-e-copy")
	for range 60 {
		rig.now = rig.now.Add(30 * time.Second)
		rig.report(t, "nexul-e-copy"+deploy.CheckSuffix)
	}
	_, err = rig.svc.RunDueJobs(t.Context())
	require.NoError(t, err)
	assert.Empty(t, jobs.sent, "a job due once the copy is idle does not start")
	rig.fallAsleep(t)

	rig.now = rig.now.Add(48 * time.Hour)
	_, err = rig.svc.RunDueChecks(t.Context())
	require.NoError(t, err)
	_, err = rig.svc.RunDueJobs(t.Context())
	require.NoError(t, err)
	assert.Zero(t, rig.probed)
	assert.Empty(t, jobs.sent)
	checks, err := rig.svc.ListChecks(t.Context(), "copy-1")
	require.NoError(t, err)
	for _, c := range checks.Checks {
		assert.NotEqual(t, deploy.CheckDown, c.Status)
		assert.True(t, c.NextRunAt.After(rig.now), "it is looked at again later")
	}
	runs, err := rig.svc.GetStack(t.Context(), "copy-1")
	require.NoError(t, err)
	listed, err := rig.svc.ListJobs(t.Context(), runs.ID)
	require.NoError(t, err)
	assert.Nil(t, listed[0].LastRun)
	assert.Empty(t, rig.runner.asked, "nothing of this woke it")
}

// TestSleep_StoppingIsNoCrash: the containers go down with whatever code their stop gives them, live or in the snapshot a
// runner sends as it connects.
func TestSleep_StoppingIsNoCrash(t *testing.T) {
	rig := newSleepRig(t)
	rig.fallAsleep(t)
	container := map[string]any{"machine": copyMachine, "container": "copy-1-web-1", "project": "api-x", "service": "web", "action": "die", "exit_code": 137}
	require.NoError(t, rig.svc.HandleContainerEvent(t.Context(), busEvent(t, deploy.TopicRunnerContainerEvent, container)))
	states := map[string]any{"machine": copyMachine, "states": []map[string]any{{"container": "copy-1-web-1", "project": "api-x", "service": "web", "state": "exited", "exit_code": 137}}}
	require.NoError(t, rig.svc.HandleContainerStates(t.Context(), busEvent(t, deploy.TopicRunnerContainerStates, states)))
	open, err := rig.svc.OpenOutages(t.Context(), "copy-1")
	require.NoError(t, err)
	assert.Empty(t, open)
}

// TestSleep_AWokenServiceThatCrashesAtOnceIsAnOutage: it dies before the runner has said that the copy is up.
func TestSleep_AWokenServiceThatCrashesAtOnceIsAnOutage(t *testing.T) {
	rig := newSleepRig(t)
	rig.fallAsleep(t)
	_, err := rig.svc.WakeStack(t.Context(), "copy-1")
	require.NoError(t, err)
	<-rig.runner.asked
	died := map[string]any{"machine": copyMachine, "container": "copy-1-web-1", "project": "api-x", "service": "web", "action": "die", "exit_code": 1}
	require.NoError(t, rig.svc.HandleContainerEvent(t.Context(), busEvent(t, deploy.TopicRunnerContainerEvent, died)))
	rig.runner.fail <- nil
	open, err := rig.svc.OpenOutages(t.Context(), "copy-1")
	require.NoError(t, err)
	assert.Len(t, open, 1)
}

// TestSleep_ManyVisitorsBehindOneAddressStillGetAPageThatReloads: a gateway's visitors all come from its address.
func TestSleep_ManyVisitorsBehindOneAddressStillGetAPageThatReloads(t *testing.T) {
	rig := newSleepRig(t)
	rig.fallAsleep(t)
	gate := publicweb.NewGate()
	page := deploy.NewAsleepHandler(rig.svc, gate, testutil.DiscardLogger()).Routes()
	codes := map[int]int{}
	for range publicweb.Burst + 20 {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, deploy.AsleepPath+"c-copy", http.NoBody)
		req.Header.Set("Accept", "text/html")
		page.ServeHTTP(w, req)
		codes[w.Code]++
		assert.Contains(t, w.Body.String(), "This preview is starting")
		assert.Contains(t, w.Body.String(), `http-equiv="refresh"`)
	}
	assert.Positive(t, codes[http.StatusTooManyRequests])
	other := httptest.NewRecorder()
	gate.Wrap(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })(other, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/pub/docs/", http.NoBody))
	assert.Equal(t, http.StatusOK, other.Code, "the instance's own public pages have their budget left")
}

func TestSleep_WhatTheRunnerCouldNotDo(t *testing.T) {
	t.Run("a stop nobody answered for leaves it asleep, so its next request starts it", func(t *testing.T) {
		rig := newSleepRig(t)
		rig.runner.fail <- errors.New("no answer within 2m15s")
		rig.quiet(t, 31*time.Minute)
		<-rig.runner.asked
		rig.settled(t)
		require.True(t, rig.sleepOf(t, "copy-1").Asleep, "its containers may be stopped, and nothing else would start them")
		rig.runner.fail <- nil
		rig.report(t, "nexul-e-copy"+deploy.AsleepSuffix)
		assert.Contains(t, <-rig.runner.asked, "wake api-x")
		require.Eventually(t, func() bool { return !rig.sleepOf(t, "copy-1").Asleep }, 30*time.Second, time.Millisecond)
	})
	t.Run("a stop that never happened shows in the runner's next look, once none can be under way", func(t *testing.T) {
		rig := newSleepRig(t)
		rig.runner.fail <- errors.New("no answer within 2m15s")
		rig.quiet(t, 31*time.Minute)
		<-rig.runner.asked
		rig.settled(t)
		look := func(names ...string) {
			states := make([]map[string]any, 0, len(names))
			for _, name := range names {
				states = append(states, map[string]any{"container": name, "project": "api-x", "service": strings.TrimSuffix(strings.TrimPrefix(name, "copy-1-"), "-1"), "state": "running"})
			}
			require.NoError(t, rig.svc.HandleContainerStates(t.Context(), busEvent(t, deploy.TopicRunnerContainerStates, map[string]any{"machine": copyMachine, "states": states})))
		}
		look("copy-1-web-1")
		assert.True(t, rig.sleepOf(t, "copy-1").Asleep, "the stop may still be at it")
		rig.now = rig.now.Add(10 * time.Minute)
		look("copy-1-db-1")
		assert.True(t, rig.sleepOf(t, "copy-1").Asleep, "the service its hostname leads to is down")
		look("copy-1-db-1", "copy-1-web-1")
		assert.False(t, rig.sleepOf(t, "copy-1").Asleep)
	})
	t.Run("a copy it could not start says why, and is asked for again a while later", func(t *testing.T) {
		rig := newSleepRig(t)
		rig.fallAsleep(t)
		rig.runner.fail <- errors.New("docker is not running")
		_, err := rig.svc.WakeStack(t.Context(), "copy-1")
		require.NoError(t, err)
		<-rig.runner.asked
		require.Eventually(t, func() bool { return rig.sleepOf(t, "copy-1").Error != "" }, 30*time.Second, time.Millisecond)
		assert.Equal(t, "docker is not running", rig.sleepOf(t, "copy-1").Error)
		assert.Equal(t, 1, countTopic(t, rig.store, deploy.TopicStackWakeFailed))
		var logs bytes.Buffer
		mux := httpx.NewServeMux()
		mux.Handle(deploy.AsleepPath+"{container}", deploy.NewAsleepHandler(rig.svc, publicweb.NewGate(), testutil.DiscardLogger()).Routes())
		logging.Observe(slog.New(slog.NewTextHandler(&logs, nil)), mux).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, deploy.AsleepPath+"c-copy", http.NoBody))
		assert.Contains(t, logs.String(), "http request failed")

		_, err = rig.svc.WakeStack(t.Context(), "copy-1")
		require.NoError(t, err)
		rig.nothingAsked(t)
		rig.now = rig.now.Add(time.Minute)
		rig.runner.fail <- nil
		rig.report(t, "nexul-e-copy"+deploy.AsleepSuffix)
		<-rig.runner.asked
		require.Eventually(t, func() bool { return !rig.sleepOf(t, "copy-1").Asleep }, 30*time.Second, time.Millisecond)
	})
}

func TestSleep_ADeployLeavesTheCopyAwake(t *testing.T) {
	rig := newSleepRig(t)
	rig.fallAsleep(t)
	d, err := rig.svc.Deploy(t.Context(), deploy.DeployRequest{StackID: "copy-1", Image: "acme/api:2"})
	require.NoError(t, err)
	_, err = rig.svc.WakeStack(t.Context(), "copy-1")
	require.NoError(t, err)
	rig.nothingAsked(t)
	require.NoError(t, rig.svc.HandleStatusChanged(t.Context(), busEvent(t, deploy.TopicDeployStatusChanged, map[string]any{"id": d.ID, "status": "healthy"})))
	assert.False(t, rig.sleepOf(t, "copy-1").Asleep)
}

// TestSleep_SwitchingItOnStartsTheIdleTime: a copy nobody watched until now is not idle since its last recorded request.
func TestSleep_SwitchingItOnStartsTheIdleTime(t *testing.T) {
	rig := newSleepRig(t)
	rig.quiet(t, time.Minute)
	base, err := rig.svc.GetStack(t.Context(), "svc-1")
	require.NoError(t, err)
	set := func(minutes int) {
		base.BranchDeployRules[0].SleepAfterMinutes = minutes
		_, err := rig.svc.UpdateStack(t.Context(), *base)
		require.NoError(t, err)
	}
	set(0)
	rig.quiet(t, 2*time.Hour)
	rig.nothingAsked(t)
	set(30)
	rig.quiet(t, 25*time.Minute)
	rig.nothingAsked(t)
	rig.fallAsleep(t)
}

func busEvent(t *testing.T, topic string, payload any) eventbus.Event {
	t.Helper()
	b, err := json.Marshal(payload)
	require.NoError(t, err)
	return eventbus.Event{ID: "e-1", Topic: topic, Payload: b}
}

// A stop that came after would leave the copy marked awake with nothing running, so its hostname answers an error for good.
func TestSleep_WhatStartsItWhileTheGatewaysAreTold_IsNotStopped(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(*testing.T, *sleepRig){
		"a wake": func(t *testing.T, rig *sleepRig) {
			t.Helper()
			_, err := rig.svc.WakeStack(t.Context(), "copy-1")
			assert.NoError(t, err)
			assert.Equal(t, "wake api-x copy-1-web-1:80", <-rig.runner.asked)
		},
		"a deploy": func(t *testing.T, rig *sleepRig) {
			t.Helper()
			_, err := rig.svc.Deploy(t.Context(), deploy.DeployRequest{StackID: "copy-1", Ref: "sha2"})
			assert.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rig := newSleepRig(t)
			var told sync.Once
			rig.svc.SetSleep(rig.store.StackSleep, rig.runner, func(context.Context, string) error {
				told.Do(func() { start(t, rig) })
				return nil
			})
			rig.runner.fail <- nil
			rig.runner.fail <- nil
			rig.quiet(t, 30*time.Minute)
			rig.nothingAsked(t)
			rig.quiet(t, 30*time.Second)
			rig.svc.WaitForSleeps()
			rig.nothingAsked(t)
		})
	}
}
