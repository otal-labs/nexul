package runner

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

// metricsEvery is how often a machine runner samples its host; the server keeps one sample a minute per machine.
const metricsEvery = time.Minute

// HostSample is one reading of a machine's root file system and memory, in bytes. Memory is 0 of 0 where the host has
// no /proc/meminfo to read.
type HostSample struct {
	DiskUsed    int64 `json:"disk_used"`
	DiskTotal   int64 `json:"disk_total"`
	MemoryUsed  int64 `json:"memory_used"`
	MemoryTotal int64 `json:"memory_total"`
}

// SampleHost reads this host's root file system and, on Linux, its memory: what a machine runner reports.
func SampleHost() (HostSample, error) {
	return sampleHost("/", "/proc/meminfo")
}

// sampleHost reads the file system holding root and the meminfo file; a disk that cannot be read fails the sample.
func sampleHost(root, meminfo string) (HostSample, error) {
	used, total, err := diskUsage(root)
	if err != nil {
		return HostSample{}, err
	}
	s := HostSample{DiskUsed: used, DiskTotal: total}
	s.MemoryUsed, s.MemoryTotal = memoryUsage(meminfo)
	return s, nil
}

// memoryUsage is MemTotal less MemAvailable from a meminfo file, what free(1) calls used; 0 of 0 when it can't be read.
func memoryUsage(path string) (used, total int64) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // a file opened only to read has nothing to flush on close
	fields := map[string]int64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 10, 64)
		if err == nil {
			fields[name] = kb * 1024
		}
	}
	total, available := fields["MemTotal"], fields["MemAvailable"]
	if total <= 0 || available > total {
		return 0, 0
	}
	return total - available, total
}

// startMetrics starts the sample loop on the server's first metrics_wanted of a connection, for a machine runner that
// can read its host; it reports whether the loop runs. Container stats ride along only when that frame asked for them.
func (c *Client) startMetrics(ctx context.Context, conn *websocket.Conn, loops *sync.WaitGroup, running bool, ask Frame) bool {
	if running || c.cfg.Personal || c.cfg.Host == nil {
		return running
	}
	stats := ask.StatsWanted && c.cfg.Containers != nil
	loops.Go(func() {
		defer logging.Recover(c.log, "host metrics")
		c.watchMetrics(ctx, conn, stats)
	})
	return true
}

// watchMetrics samples the host every metricsEvery; a failed read sends nothing, so the minute reads as missing. A
// failed container read still sends the host's sample, without stats.
func (c *Client) watchMetrics(ctx context.Context, conn *websocket.Conn, stats bool) {
	ticker := time.NewTicker(metricsEvery)
	defer ticker.Stop()
	for {
		s, err := c.cfg.Host()
		if err != nil {
			c.log.Debug("host metrics unavailable", "runner", c.cfg.Name, "error", err)
		}
		if err == nil {
			f := Frame{Type: FrameMachineMetrics, Metrics: &s}
			if stats {
				f.Stats = c.containerStats(ctx)
			}
			c.sendFrame(ctx, conn, f)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
