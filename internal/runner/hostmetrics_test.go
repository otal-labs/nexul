package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestHost_MetricsBecomeAnInternalBusEventStampedWithTheMachine(t *testing.T) {
	f := newT3Fixture(t)
	_, deploy := f.control(t, f.deploy)
	_, alice := f.control(t, f.alice)
	ctx := t.Context()
	sample := HostSample{DiskUsed: 90, DiskTotal: 100, MemoryUsed: 1, MemoryTotal: 4}

	require.NoError(t, wsjson.Write(ctx, alice, Frame{Type: FrameMachineMetrics, Metrics: &sample}))
	require.NoError(t, wsjson.Write(ctx, deploy, Frame{Type: FrameMachineMetrics, Metrics: &sample}))

	eventually(t, 2*time.Second, func() bool { return len(f.bus.topicEvents(TopicMachineMetrics)) > 0 })
	require.Len(t, f.bus.topicEvents(TopicMachineMetrics), 1, "a personal runner's sample is dropped")
	var ev MachineMetricsEvent
	require.NoError(t, json.Unmarshal(f.bus.topicEvents(TopicMachineMetrics)[0].Payload, &ev))
	assert.Equal(t, MachineMetricsEvent{MachineID: "m-m1", Sample: sample}, ev, "the machine is the runner's own")
}
