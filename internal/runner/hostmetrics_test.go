package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestMemoryUsage_ReadsTotalLessAvailableFromMeminfo(t *testing.T) {
	tests := []struct {
		name        string
		meminfo     string
		used, total int64
	}{
		{"a Linux meminfo", "MemTotal:        8000 kB\nMemFree:          500 kB\nMemAvailable:    6000 kB\n", 2000 * 1024, 8000 * 1024},
		{"no MemTotal reads as unknown", "MemAvailable:    6000 kB\n", 0, 0},
		{"more available than total reads as unknown", "MemTotal: 10 kB\nMemAvailable: 20 kB\n", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "meminfo")
			require.NoError(t, os.WriteFile(path, []byte(tt.meminfo), 0o600))
			used, total := memoryUsage(path)
			assert.Equal(t, tt.used, used)
			assert.Equal(t, tt.total, total)
		})
	}
	used, total := memoryUsage(filepath.Join(t.TempDir(), "missing"))
	assert.Zero(t, used+total, "a host without meminfo reports no memory")
}

func TestSampleHost_FailsWithoutADiskToRead(t *testing.T) {
	_, err := sampleHost(filepath.Join(t.TempDir(), "missing"), "")
	assert.Error(t, err)
}

// TestHost_AsksMachineRunnersForOneSampleAMinute: the server asks a machine's runner for metrics on connect, stamps each
// sample with the runner's own machine, takes one a minute per connection while a second runner on the machine still
// counts, and drops a person's computer's.
func TestHost_AsksMachineRunnersForOneSampleAMinute(t *testing.T) {
	var now atomic.Pointer[time.Time]
	now.Store(new(time.Date(2026, 12, 9, 10, 0, 5, 0, time.UTC)))
	repo := newFakeRunnerRepo()
	bus := newFakeBus()
	h := newTestHandler(bus, repo, func(c *HandlerConfig) {
		c.Metrics = true
		c.Now = func() time.Time { return *now.Load() }
	})
	srv := serveRunners(t, streamMux(h))
	f := &streamFixture{h: h, srv: srv}
	edge := repo.enrolled("r-edge", "edge", "m1")
	edge2 := repo.enrolled("r-edge2", "edge2", "m1")
	alice := repo.personal("r-alice", "u-alice", "c-laptop")
	frames, first := f.control(t, edge)
	_, second := f.control(t, edge2)
	_, laptop := f.control(t, alice)
	ctx := t.Context()
	sample := HostSample{DiskUsed: 90, DiskTotal: 100, MemoryUsed: 1, MemoryTotal: 4}
	stats := []ContainerStat{{Name: "shop-web-1", CPUMillicores: 250, MemoryUsed: 1, MemoryLimit: 2}}
	send := func(conn *websocket.Conn) {
		require.NoError(t, wsjson.Write(ctx, conn, Frame{Type: FrameMachineMetrics, Metrics: &sample, Stats: stats}))
	}
	samples := func() []eventbus.Event { return bus.topicEvents(TopicMachineMetrics) }

	asked := false
	for !asked {
		select {
		case fr := <-frames:
			asked = fr.Type == FrameMetricsWanted
			assert.True(t, !asked || fr.StatsWanted, "a server that stores stats asks for them")
		case <-time.After(2 * time.Second):
			t.Fatal("the machine runner was never asked for metrics")
		}
	}

	send(laptop)
	send(first)
	send(first)
	send(second)
	eventually(t, 2*time.Second, func() bool { return len(samples()) >= 2 })
	now.Store(new(time.Date(2026, 12, 9, 10, 1, 0, 0, time.UTC)))
	send(first)
	eventually(t, 2*time.Second, func() bool { return len(samples()) >= 3 })

	require.Len(t, samples(), 3, "one per connection per minute; the laptop's and the repeat are dropped")
	var ev MachineMetricsEvent
	require.NoError(t, json.Unmarshal(samples()[0].Payload, &ev))
	assert.Equal(t, MachineMetricsEvent{MachineID: "m-m1", Machine: "m1", Sample: sample, Stats: stats}, ev, "the machine is the runner's own")
}

// TestHandler_AnUnknownFrameTypeIsSkippedAndAMalformedOneEndsTheConnection: a newer runner's frame must not cut it off
// from an older server, while a frame this build knows and cannot read still does.
func TestHandler_AnUnknownFrameTypeIsSkippedAndAMalformedOneEndsTheConnection(t *testing.T) {
	tests := []struct {
		name  string
		frame string
		kept  bool
	}{
		{"a frame type from a newer runner", `{"type":"from_a_newer_runner"}`, true},
		{"a known frame missing what it needs", `{"type":"machine_metrics"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newT3Fixture(t)
			_, conn := f.control(t, f.deploy)
			require.NoError(t, conn.Write(t.Context(), websocket.MessageText, []byte(tt.frame)))
			if !tt.kept {
				eventually(t, 2*time.Second, func() bool { return len(f.h.Runners()) == 0 })
				return
			}
			require.NoError(t, wsjson.Write(t.Context(), conn, Frame{Type: FrameHeartbeat}))
			eventually(t, 2*time.Second, func() bool { return f.repo.heartbeatCount() == 1 })
			assert.Len(t, f.h.Runners(), 1)
		})
	}
}

// TestClient_SamplesOnlyOnceTheServerAsks: a runner whose server never sends metrics_wanted, as an older server never
// does, reads nothing and sends no machine_metrics; asked, it sends them.
func TestClient_SamplesOnlyOnceTheServerAsks(t *testing.T) {
	cases := []struct {
		name  string
		ask   *Frame
		stats []ContainerStat
	}{
		{name: "never asked"},
		{name: "asked by a server that predates stats", ask: &Frame{Type: FrameMetricsWanted}},
		{name: "asked for stats", ask: &Frame{Type: FrameMetricsWanted, StatsWanted: true}, stats: []ContainerStat{
			{Name: "shop-db-1", CPUMillicores: 15, MemoryUsed: 512 << 20, MemoryLimit: 2 << 30},
			{Name: "shop-web-1", CPUMillicores: 1533, MemoryUsed: 24_600_000, MemoryLimit: 2 << 30},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := make(chan Frame, 1)
			srv := wsTestServer(t, func(ctx context.Context, conn *websocket.Conn) {
				if tc.ask != nil {
					_ = wsjson.Write(ctx, conn, *tc.ask) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
				}
				for {
					var fr Frame
					if err := wsjson.Read(ctx, conn, &fr); err != nil {
						return
					}
					if fr.Type == FrameMachineMetrics || (tc.ask == nil && fr.Type == FrameHeartbeat) {
						got <- fr
						return
					}
				}
			})
			var reads atomic.Int32
			docker := &fakeHostDocker{up: make(chan struct{}), stats: `{"name":"shop-web-1","cpu":"153.27%","memory":"24.6MB / 2GiB"}
{"name":"shop-db-1","cpu":"1.5%","memory":"512MiB / 2GiB"}
{"name":"stopping","cpu":"--","memory":"-- / --"}
`}
			c := newTestClient(wsURL(srv), &fakeExecutor{})
			c.cfg.Containers = docker.watch()
			c.cfg.Host = func() (HostSample, error) {
				reads.Add(1)
				return HostSample{DiskUsed: 1, DiskTotal: 2}, nil
			}
			cancel, done := runClient(t, c)
			select {
			case fr := <-got:
				assert.Equal(t, map[bool]FrameType{false: FrameHeartbeat, true: FrameMachineMetrics}[tc.ask != nil], fr.Type)
				assert.Equal(t, tc.stats, fr.Stats, "stats come only when asked for, biggest first, unmeasurable lines left out")
			case <-time.After(2 * time.Second):
				t.Fatal("the server heard nothing from the runner")
			}
			cancel()
			assert.NoError(t, <-done)
			assert.Equal(t, tc.ask != nil, reads.Load() > 0, "the host is read only once the server asks")
			assert.Equal(t, tc.stats != nil, slices.ContainsFunc(docker.outputs, func(a []string) bool { return a[0] == "stats" }),
				"docker stats runs only for a server that wants them")
		})
	}
}
