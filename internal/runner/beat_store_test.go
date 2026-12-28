package runner

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingBeats fails the next stored beats.
type failingBeats struct {
	*fakeRunnerRepo
	fails int
}

func (r *failingBeats) Heartbeat(ctx context.Context, id string, at time.Time) error {
	if r.fails > 0 {
		r.fails--
		return errors.New("database is locked")
	}
	return r.fakeRunnerRepo.Heartbeat(ctx, id, at)
}

// beatRig is one connected runner on a machine, whose beats the test sends.
type beatRig struct {
	h    *Handler
	repo *failingBeats
	bus  *fakeBus
	conn *runnerConn
	// tick lets the ten seconds between two beats pass.
	tick func()
}

func newBeatRig(t *testing.T, tick func()) *beatRig {
	t.Helper()
	repo := &failingBeats{fakeRunnerRepo: newFakeRunnerRepo()}
	require.NoError(t, repo.Create(t.Context(), &Runner{ID: "r-1"}))
	require.NoError(t, repo.machines.Create(t.Context(), &Machine{ID: "m-1", Name: "prod"}))
	bus := newFakeBus()
	h := newTestHandler(bus, repo, func(c *HandlerConfig) { c.Machines = repo.machines })
	conn := newTestConn()
	conn.machineID = "m-1"
	h.conns["r-1"] = conn
	return &beatRig{h: h, repo: repo, bus: bus, conn: conn, tick: tick}
}

// beat sends n beats, a tick apart, and returns how many reached the runner's row.
func (r *beatRig) beat(t *testing.T, n int) int {
	t.Helper()
	before := r.repo.heartbeats
	for range n {
		r.tick()
		_ = r.h.dispatchFrame(t.Context(), r.conn, Frame{Type: FrameHeartbeat, TS: time.Now().Unix()}) //nolint:errcheck // a write that fails is part of a test
	}
	return r.repo.heartbeats - before
}

// Every runner beats every ten seconds for as long as it runs, and each beat stored is two write transactions.
func TestHeartbeat_IsStoredOnceAMinuteAndHeardEveryTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBeatRig(t, func() { time.Sleep(10 * time.Second) })

		assert.Equal(t, 1, r.beat(t, 1), "the first one, which puts right a runner marked as gone")
		assert.Equal(t, 10, r.beat(t, 60), "ten minutes")
		assert.Equal(t, 11, r.repo.machines.touches, "the machine's with the runner's")
		assert.Len(t, r.bus.topicEvents(TopicRunnerHeartbeat), 61, "whoever follows the beats hears each")
		assert.WithinDuration(t, time.Now(), r.conn.lastBeat(), 0, "the watchdog goes by every one")
	})
}

func TestHeartbeat_WhatCannotWaitAMinuteIsStoredWithTheNextBeat(t *testing.T) {
	for name, happens := range map[string]func(r *beatRig){
		"a beat that could not be stored": func(r *beatRig) {
			r.conn.storedBeat(time.Time{})
			r.repo.fails = 1
		},
		"its machine was renamed": func(r *beatRig) { r.h.MachineRenamed("m-1", "prod", "staging") },
		"it could not be marked as back": func(r *beatRig) {
			gone := r.repo.runners
			r.repo.runners = nil
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			r.h.backAgain(ctx, "r-1")
			r.repo.runners = gone
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newBeatRig(t, func() { time.Sleep(10 * time.Second) })
				require.Equal(t, 1, r.beat(t, 2))
				happens(r)
				failed := r.repo.fails
				assert.Equal(t, 1, r.beat(t, 1+failed))
				assert.Zero(t, r.beat(t, 5), "and then once a minute again")
			})
		})
	}
}

func TestHeartbeat_AMachineThatCouldNotBeTouchedIsTouchedWithTheNextBeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBeatRig(t, func() { time.Sleep(10 * time.Second) })
		machines := r.repo.machines.machines
		r.repo.machines.machines = nil
		r.beat(t, 1)
		r.repo.machines.machines = machines

		r.beat(t, 3)

		assert.Equal(t, 1, r.repo.machines.touches)
	})
}

// While a runner is there its machine's last_seen may trail by a minute; once it is gone that is all there is to go by.
func TestHandler_Disconnect_StoresTheMachinesLastBeat(t *testing.T) {
	repo, bus := newFakeRunnerRepo(), newFakeBus()
	h := newTestHandler(bus, repo)
	srv := serveRunners(t, h)
	conn, _, err := dialRunner(t.Context(), srv, repo.enrolled("r-1", "r-1", "prod"), "")
	require.NoError(t, err)
	seen := func() time.Time {
		machines, err := repo.machines.List(t.Context())
		require.NoError(t, err)
		require.Len(t, machines, 1)
		return machines[0].LastSeen
	}
	for beats := 1; beats <= 2; beats++ {
		require.NoError(t, wsjson.Write(t.Context(), conn, Frame{Type: FrameHeartbeat, TS: time.Now().Unix()}))
		eventually(t, 20*time.Second, func() bool { return len(bus.topicEvents(TopicRunnerHeartbeat)) == beats })
	}
	stored := seen()
	h.mu.Lock()
	last := h.conns["r-1"].lastBeat()
	h.mu.Unlock()
	require.True(t, last.After(stored), "the second beat stayed in memory")

	require.NoError(t, conn.CloseNow())

	eventually(t, 20*time.Second, func() bool { return len(bus.topicEvents(TopicRunnerDisconnected)) == 1 })
	assert.WithinDuration(t, last, seen(), 0)
}
