//go:build !race

// One goroutine walks hours of checks over a real database: 1.4 s, and 37 under the race detector, which can find nothing here.

package deploy_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// outageRig follows the scheduler's own waits over stacks on several machines, with a network the test breaks: down is
// the hostnames nothing answers on, offline the machines whose runner is gone.
type outageRig struct {
	store   *storage.Store
	svc     *deploy.Service
	now     time.Time
	routes  []deploy.RequestRoute
	down    map[string]bool
	offline map[string]bool
	// told is when each check_failed event was written, by hostname, and the pause events in order.
	told   map[string]time.Time
	began  map[string]time.Time
	paused []string
	seen   map[string]bool
	probes sync.Mutex
}

func (r *outageRig) Routes(context.Context) ([]deploy.RequestRoute, error) { return r.routes, nil }

func (*outageRig) TunnelCounts(context.Context, string, []string, time.Time, time.Time) ([]deploy.HostMinute, error) {
	return nil, nil
}

func newOutageRig(t *testing.T) *outageRig {
	t.Helper()
	rig := &outageRig{
		store: openStore(t), now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), down: map[string]bool{}, offline: map[string]bool{},
		told: map[string]time.Time{}, began: map[string]time.Time{}, seen: map[string]bool{},
	}
	rig.start(t)
	return rig
}

// start wires a new server over the same database, as a restart does.
func (r *outageRig) start(t *testing.T) {
	t.Helper()
	r.svc = newService(t, r.store)
	deploy.SetClock(r.svc, func() time.Time { return r.now })
	r.svc.SetRequestCounts(r, r.store.RequestMinutes)
	r.svc.SetMachineOnline(func(machine string) bool { return !r.offline[machine] })
	r.svc.SetChecks(r.store.StackChecks, func(_ context.Context, url string) deploy.ProbeResult {
		r.probes.Lock()
		defer r.probes.Unlock()
		host, _, _ := strings.Cut(strings.TrimPrefix(url, "https://"), "/")
		if r.down[host] {
			return deploy.ProbeResult{Status: deploy.CheckUnreachable}
		}
		return deploy.ProbeResult{Status: deploy.CheckUp, Code: 200}
	}, nil)
	require.NoError(t, r.svc.ResumeChecks(t.Context()))
}

// site puts a hostname on a stack of machine and checks each of paths on it every interval.
func (r *outageRig) site(t *testing.T, machine, stack, host string, every time.Duration, paths ...string) {
	t.Helper()
	container := "c-" + stack
	if !slices.ContainsFunc(r.routes, func(route deploy.RequestRoute) bool { return route.ContainerID == container }) {
		require.NoError(t, r.store.Stacks.Create(t.Context(), &deploy.Stack{
			ID: stack, ProjectID: "project-general", Name: stack, Slug: stack, Machine: machine, Strategy: deploy.StrategyCompose, Managed: true,
			CreatedAt: r.now, UpdatedAt: r.now,
		}))
		require.NoError(t, r.store.Services.Create(t.Context(), &deploy.Container{ID: container, StackID: stack, Name: "web"}))
	}
	r.routes = append(r.routes, deploy.RequestRoute{Router: "r-" + host, Hostname: host, ContainerID: container})
	for _, path := range paths {
		_, err := r.svc.CreateCheck(t.Context(), stack, deploy.CheckInput{
			Kind: deploy.CheckHTTP, Hostname: &host, Path: &path, IntervalSeconds: ptr(int(every.Seconds())), Enabled: on(),
		})
		require.NoError(t, err)
	}
}

func (r *outageRig) fail(hosts ...string) {
	for _, h := range hosts {
		r.down[h] = true
	}
}

// run lets d pass, waking when the scheduler asked to, and notes what was told when.
func (r *outageRig) run(t *testing.T, d time.Duration) {
	t.Helper()
	for end := r.now.Add(d); r.now.Before(end); {
		wait, err := r.svc.RunDueChecks(t.Context())
		require.NoError(t, err)
		pending, err := r.store.Outbox.Unpublished(t.Context(), 1000)
		require.NoError(t, err)
		for _, e := range pending {
			if r.seen[e.ID] {
				continue
			}
			r.seen[e.ID] = true
			if e.Topic == deploy.TopicChecksPaused || e.Topic == deploy.TopicChecksResumed {
				r.paused = append(r.paused, strings.TrimPrefix(e.Topic, "instance.checks_"))
			}
			if e.Topic == deploy.TopicCheckFailed {
				var p deploy.CheckEvent
				require.NoError(t, json.Unmarshal(e.Payload, &p))
				r.told[p.Hostname], r.began[p.Hostname] = r.now, p.StartedAt
			}
		}
		r.now = r.now.Add(min(max(wait, time.Second), end.Sub(r.now)))
	}
}

// toldWithin asserts that exactly hosts were told, each by limit after from.
func (r *outageRig) toldWithin(t *testing.T, from time.Time, limit time.Duration, hosts ...string) {
	t.Helper()
	assert.ElementsMatch(t, hosts, slices.Collect(maps.Keys(r.told)))
	for host, at := range r.told {
		assert.LessOrEqual(t, at.Sub(from), limit, host)
	}
}

const (
	// enough is the longest three failures of a check probed every minute take.
	enough = 3 * time.Minute
	// latest is that and the longest an episode is held back.
	latest = enough + 10*time.Minute
)

// TestCheckPause_ARealOutageIsToldAtOnce: outages the server can explain without blaming itself hold nothing back.
func TestCheckPause_ARealOutageIsToldAtOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		sites func(*testing.T, *outageRig)
		hit   func(*outageRig)
		dead  []string
	}{
		{"three dead checks probed five times as often as four healthy ones", func(t *testing.T, r *outageRig) {
			for _, s := range []string{"a", "b", "c"} {
				r.site(t, "box-1", s, s+".example.com", time.Minute, "/")
			}
			for _, s := range []string{"d", "e", "f", "g"} {
				r.site(t, "box-1", s, s+".example.com", 5*time.Minute, "/")
			}
		}, func(r *outageRig) { r.fail("a.example.com", "b.example.com", "c.example.com") }, []string{"a.example.com", "b.example.com", "c.example.com"}},
		{"the one machine behind every stack", func(t *testing.T, r *outageRig) {
			for _, s := range []string{"a", "b", "c", "d"} {
				r.site(t, "box-1", s, s+".example.com", time.Minute, "/")
			}
		}, func(r *outageRig) {
			r.offline["box-1"] = true
			r.fail("a.example.com", "b.example.com", "c.example.com", "d.example.com")
		}, []string{"a.example.com", "b.example.com", "c.example.com", "d.example.com"}},
		{"one of two machines, with most of the hostnames", func(t *testing.T, r *outageRig) {
			for _, s := range []string{"a", "b", "c", "d"} {
				r.site(t, "box-1", s, s+".example.com", time.Minute, "/")
			}
			r.site(t, "box-2", "e", "e.example.com", time.Minute, "/")
		}, func(r *outageRig) {
			r.offline["box-1"] = true
			r.fail("a.example.com", "b.example.com", "c.example.com", "d.example.com")
		}, []string{"a.example.com", "b.example.com", "c.example.com", "d.example.com"}},
		{"three paths of one hostname", func(t *testing.T, r *outageRig) {
			r.site(t, "box-1", "a", "a.example.com", time.Minute, "/", "/login", "/health")
			r.site(t, "box-1", "b", "b.example.com", time.Minute, "/")
		}, func(r *outageRig) { r.fail("a.example.com") }, []string{"a.example.com"}},
		{"three hostnames of one stack", func(t *testing.T, r *outageRig) {
			for _, h := range []string{"a", "b", "c"} {
				r.site(t, "box-1", "shop", h+".example.com", time.Minute, "/")
			}
		}, func(r *outageRig) { r.fail("a.example.com", "b.example.com", "c.example.com") }, []string{"a.example.com", "b.example.com", "c.example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newOutageRig(t)
			tt.sites(t, rig)
			rig.run(t, 10*time.Minute)
			require.Empty(t, rig.told)

			from := rig.now
			tt.hit(rig)
			rig.run(t, 30*time.Minute)

			assert.Empty(t, rig.paused)
			rig.toldWithin(t, from, enough, tt.dead...)
		})
	}
}

// threeStacks is three hostnames on three stacks of two machines, healthy for ten minutes.
func threeStacks(t *testing.T) (*outageRig, []string) {
	t.Helper()
	rig := newOutageRig(t)
	rig.site(t, "box-1", "a", "a.example.com", time.Minute, "/")
	rig.site(t, "box-1", "b", "b.example.com", time.Minute, "/")
	rig.site(t, "box-2", "c", "c.example.com", time.Minute, "/")
	rig.run(t, 10*time.Minute)
	require.Empty(t, rig.told)
	return rig, []string{"a.example.com", "b.example.com", "c.example.com"}
}

// TestCheckPause_TheServersOwnFaultOpensNothing: every hostname fails while the machines behind them are up, the server
// restarts in the middle, and then all answer: the Owners were told once and nobody else was.
func TestCheckPause_TheServersOwnFaultOpensNothing(t *testing.T) {
	t.Parallel()
	for name, offline := range map[string][]string{"the machines are up": nil, "it is cut off from every machine": {"box-1", "box-2"}} {
		t.Run(name, func(t *testing.T) {
			rig, hosts := threeStacks(t)
			rig.fail(hosts...)
			for _, m := range offline {
				rig.offline[m] = true
			}
			rig.run(t, 5*time.Minute)
			got, err := rig.svc.ListChecks(t.Context(), "a")
			require.NoError(t, err)
			assert.NotNil(t, got.PausedSince)
			assert.Equal(t, deploy.CheckUnreachable, got.Checks[0].Status, "a result is shown as it is")
			rig.start(t)
			rig.offline["box-1"] = true // its runner takes a moment to connect again
			rig.run(t, 40*time.Second)
			if offline == nil {
				clear(rig.offline)
			}
			rig.run(t, 2*time.Minute)
			clear(rig.down)
			clear(rig.offline)
			rig.run(t, 30*time.Minute)

			assert.Equal(t, []string{"paused", "resumed"}, rig.paused)
			assert.Empty(t, rig.told)
			got, err = rig.svc.ListChecks(t.Context(), "a")
			require.NoError(t, err)
			assert.Nil(t, got.PausedSince)
		})
	}
}

// TestCheckPause_HoldsForTenMinutesAtMost: an outage that only looks like the server's own is told ten minutes late and
// no later, dated from its third failure, with one notice however long it lasts. The same hostnames can be held again
// only once they have answered, and new ones failing beside them are told at once.
func TestCheckPause_HoldsForTenMinutesAtMost(t *testing.T) {
	t.Parallel()
	rig, hosts := threeStacks(t)
	rig.site(t, "box-2", "slow", "slow.example.com", 45*time.Minute, "/")
	from := rig.now
	rig.fail(append(hosts, "slow.example.com")...)
	rig.run(t, 40*time.Minute)

	assert.Equal(t, []string{"paused", "resumed"}, rig.paused)
	rig.toldWithin(t, from, latest, hosts...)
	for host, at := range rig.began {
		assert.LessOrEqual(t, at.Sub(from), enough, host)
	}

	rig.run(t, 2*time.Hour)
	assert.Contains(t, rig.told, "slow.example.com")
	rig.site(t, "box-1", "late", "late.example.com", time.Minute, "/")
	since := rig.now
	rig.fail("late.example.com")
	rig.run(t, 10*time.Minute)
	assert.LessOrEqual(t, rig.told["late.example.com"].Sub(since), enough+time.Minute, "its first probe is within a minute")
	assert.Len(t, rig.paused, 2)

	clear(rig.down)
	rig.run(t, 2*time.Hour)
	rig.fail(hosts...)
	rig.fail("late.example.com")
	rig.run(t, 10*time.Minute)
	assert.Equal(t, []string{"paused", "resumed", "paused"}, rig.paused, "they answered since")
}

// TestCheckPause_WhatStaysDownIsToldOnceTheRestAnswer: a hostname that is really down has its third failure during the
// hold and is probed every 20 minutes; when the rest answer, it is asked again at once rather than at its next time.
func TestCheckPause_WhatStaysDownIsToldOnceTheRestAnswer(t *testing.T) {
	t.Parallel()
	rig, hosts := threeStacks(t)
	rig.site(t, "box-2", "d", "d.example.com", 20*time.Minute, "/")
	rig.fail("d.example.com")
	rig.run(t, 36*time.Minute) // two failures; the third is due within five minutes
	rig.fail(hosts...)
	rig.run(t, 8*time.Minute)
	require.Equal(t, []string{"paused"}, rig.paused)
	require.Empty(t, rig.told)
	for _, h := range hosts {
		delete(rig.down, h)
	}
	back := rig.now
	rig.run(t, 10*time.Minute)

	assert.Equal(t, []string{"paused", "resumed"}, rig.paused)
	rig.toldWithin(t, back, time.Minute, "d.example.com")
}

// TestCheckPause_AFlappingNetworkHidesNoOutageForLonger: the server's network comes and goes, each time starting another
// hold, with one hostname really down throughout: it is told as late as one hold allows and no later.
func TestCheckPause_AFlappingNetworkHidesNoOutageForLonger(t *testing.T) {
	t.Parallel()
	rig, hosts := threeStacks(t)
	rig.site(t, "box-2", "d", "d.example.com", time.Minute, "/")
	rig.run(t, 5*time.Minute)
	from := rig.now
	rig.fail("d.example.com")
	for range 8 {
		rig.fail(hosts...)
		rig.run(t, 4*time.Minute)
		for _, h := range hosts {
			delete(rig.down, h)
		}
		rig.run(t, 70*time.Second) // long enough for every check to see an answer
	}
	rig.toldWithin(t, from, latest, "d.example.com")
	assert.Contains(t, rig.paused, "paused")
}

// TestCheckPause_EndsWithTheLastUptimeCheck removes every uptime check during a hold: the next pass forgets it.
func TestCheckPause_EndsWithTheLastUptimeCheck(t *testing.T) {
	t.Parallel()
	rig, hosts := threeStacks(t)
	rig.fail(hosts...)
	rig.run(t, 5*time.Minute)
	require.Equal(t, []string{"paused"}, rig.paused)
	for _, stack := range []string{"a", "b", "c"} {
		got, err := rig.svc.ListChecks(t.Context(), stack)
		require.NoError(t, err)
		require.NoError(t, rig.svc.DeleteCheck(t.Context(), stack, got.Checks[0].ID))
	}

	rig.run(t, time.Minute)

	assert.Equal(t, []string{"paused", "resumed"}, rig.paused)
	pause, err := rig.store.StackChecks.CheckPause(t.Context())
	require.NoError(t, err)
	assert.Nil(t, pause)
	assert.Empty(t, rig.told)
}
