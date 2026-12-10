package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// statsArgs reads every running container's CPU and memory once; only the fields a stat needs are printed.
var statsArgs = []string{"stats", "--no-stream", "--format", `{"name":{{json .Name}},"cpu":{{json .CPUPerc}},"memory":{{json .MemUsage}}}`}

// dockerStat is one line of statsArgs' output: "153.27%" and "24.6MiB / 1.944GiB", as docker prints them.
type dockerStat struct {
	Name   string `json:"name"`
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

var sizePattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*([kKMGTP]?i?B)$`)

var sizeUnits = map[string]float64{
	"B": 1, "kB": 1e3, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "PB": 1e15,
	"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40, "PiB": 1 << 50,
}

// containerStats reads the host's running containers, the biggest by memory first, at most MaxContainerStats of them;
// a line docker could not measure (a Windows container has no limit, a stopping one prints "--") is left out.
func (c *Client) containerStats(ctx context.Context) []ContainerStat {
	out, err := c.cfg.Containers.Output(ctx, statsArgs...)
	if err != nil {
		c.log.Debug("container stats unavailable", "runner", c.cfg.Name, "error", err)
	}
	var stats []ContainerStat
	for line := range strings.Lines(out) {
		if st, ok := parseDockerStat(line); ok {
			stats = append(stats, st)
		}
	}
	slices.SortStableFunc(stats, func(a, b ContainerStat) int { return cmp.Compare(b.MemoryUsed, a.MemoryUsed) })
	return stats[:min(len(stats), MaxContainerStats)]
}

func parseDockerStat(line string) (ContainerStat, bool) {
	var in dockerStat
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &in); err != nil || in.Name == "" || len(in.Name) > maxContainerNameLen {
		return ContainerStat{}, false
	}
	cpu, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(in.CPU), "%"), 64)
	if err != nil || cpu < 0 || math.IsNaN(cpu) {
		return ContainerStat{}, false
	}
	usedText, limitText, ok := strings.Cut(in.Memory, "/")
	used, okUsed := parseSize(usedText)
	limit, okLimit := parseSize(limitText)
	if !ok || !okUsed || !okLimit || limit <= 0 || limit > maxContainerMemory {
		return ContainerStat{}, false
	}
	// CPU is capped as a float: an infinite or huge percentage converts to a negative int64.
	return ContainerStat{
		Name:          in.Name,
		CPUMillicores: int64(math.Min(math.Round(cpu*10), maxContainerMillicores)),
		MemoryUsed:    min(used, limit),
		MemoryLimit:   limit,
	}, true
}

// parseSize reads one of docker's human sizes, "24.6MiB" or "1.9GB", as bytes.
func parseSize(text string) (int64, bool) {
	m := sizePattern.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	unit, known := sizeUnits[m[2]]
	if err != nil || !known || n*unit > math.MaxInt64/2 {
		return 0, false
	}
	return int64(math.Round(n * unit)), true
}
