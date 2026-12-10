package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TopicRunnerMachineMetrics is the internal bus topic a machine runner's sample arrives on, with its containers' stats;
// never part of the catalog.
const TopicRunnerMachineMetrics = "runner.machine_metrics"

// TopicStatsSampled says a stack has a new minute of service stats, so its open chart refetches; live only.
const TopicStatsSampled = "stack.stats_sampled"

const (
	// StatsMinute rows are kept a day, StatsSlot rows (each measure's worst minute of 15) a week: ADR 0244.
	StatsMinute         = time.Minute
	StatsSlot           = 15 * time.Minute
	statsMinuteKept     = 24 * time.Hour
	statsSlotKept       = 7 * 24 * time.Hour
	statsMaxHours       = 7 * 24
	statsMaxPoints      = 360
	statsRecentDeploys  = 50
	statsDefaultHours   = 24
	statsMaxServiceName = 128
	// MaxStatsPerMachine is the most containers a machine's minute carries, the runner protocol's own cap.
	MaxStatsPerMachine = 64
)

// ServiceStat is one stack service's CPU, in thousandths of a core, and its memory in use and limit, in bytes, summed
// over its containers.
type ServiceStat struct {
	StackID       string
	Service       string
	CPUMillicores int64
	MemoryUsed    int64
	MemoryLimit   int64
}

// StatsRow is a stored ServiceStat at its minute or slot.
type StatsRow struct {
	Minute time.Time
	ServiceStat
}

// MachineService is one service of a stack on a machine, and the container a deploy last observed it in.
type MachineService struct {
	StackID       string
	ProjectID     string
	Slug          string
	Service       string
	ContainerName string
}

// StatsRepo persists services' stats.
type StatsRepo interface {
	// ServicesOnMachine lists the services of every stack on the named machine.
	ServicesOnMachine(ctx context.Context, machine string) ([]MachineService, error)
	// AddStats stores a machine's minute in one transaction: each stat at minute grain and folded into its 15-minute
	// slot, then drops those stacks' minutes before keepMinutes and slots before keepSlots.
	AddStats(ctx context.Context, minute time.Time, stats []ServiceStat, keepMinutes, keepSlots time.Time) error
	// Stats returns a stack's rows at grain (StatsMinute or StatsSlot) from the given time on, oldest first.
	Stats(ctx context.Context, stackID string, grain time.Duration, from time.Time) ([]StatsRow, error)
}

// StatsPublisher announces a stack's new minute to open pages.
type StatsPublisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

type statsState struct {
	repo StatsRepo
	bus  StatsPublisher
}

// SetStats wires service stats; unset, samples are dropped and no stack has a chart.
func (s *Service) SetStats(repo StatsRepo, bus StatsPublisher) {
	s.stats = &statsState{repo: repo, bus: bus}
}

// StatsSampledEvent names a stack with a new minute of service stats.
type StatsSampledEvent struct {
	StackID   string    `json:"stack_id" jsonschema:"The stack sampled; the frame reaches only people who read it."`
	ProjectID string    `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
	Minute    time.Time `json:"minute" jsonschema:"The minute the stats are stored under."`
}

// containerStat and machineStats mirror the runner's sample independently (ADR 0017).
type containerStat struct {
	Name          string `json:"name"`
	CPUMillicores int64  `json:"cpu_millicores"`
	MemoryUsed    int64  `json:"memory_used"`
	MemoryLimit   int64  `json:"memory_limit"`
}

type machineStats struct {
	Machine string          `json:"machine"`
	Stats   []containerStat `json:"stats"`
}

// HandleMachineStats is the deploy side of runner.machine_metrics: it adds each container to the stack service it
// runs and stores the machine's minute in one write. A container no stack holds is dropped, and so is a sample from a
// runner too old to send stats.
func (s *Service) HandleMachineStats(ctx context.Context, ev eventbus.Event) error {
	var p machineStats
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicRunnerMachineMetrics, err))
	}
	if s.stats == nil || p.Machine == "" || len(p.Stats) == 0 {
		return nil
	}
	services, err := s.stats.repo.ServicesOnMachine(ctx, p.Machine)
	if err != nil {
		return fmt.Errorf("list services on machine %s: %w", p.Machine, err)
	}
	stats := matchStats(services, p.Stats[:min(len(p.Stats), MaxStatsPerMachine)])
	projects := map[string]string{}
	for _, sv := range services {
		projects[sv.StackID] = sv.ProjectID
	}
	if len(stats) == 0 {
		return nil
	}
	minute := s.now().UTC().Truncate(time.Minute)
	if err := s.stats.repo.AddStats(ctx, minute, stats, minute.Add(-statsMinuteKept), minute.Add(-statsSlotKept)); err != nil {
		return fmt.Errorf("store stats of machine %s: %w", p.Machine, err)
	}
	return s.announceStats(ctx, stats, projects, minute)
}

func (s *Service) announceStats(ctx context.Context, stats []ServiceStat, projects map[string]string, minute time.Time) error {
	if s.stats.bus == nil {
		return nil
	}
	stacks := map[string]bool{}
	for _, st := range stats {
		stacks[st.StackID] = true
	}
	for _, id := range slices.Sorted(maps.Keys(stacks)) {
		if err := s.stats.bus.Publish(ctx, TopicStatsSampled, StatsSampledEvent{StackID: id, ProjectID: projects[id], Minute: minute}); err != nil {
			return fmt.Errorf("announce stats of stack %s: %w", id, err)
		}
	}
	return nil
}

var replicaSuffix = regexp.MustCompile(`[-_][0-9]+$`)

// matchStats sums the containers into the services they run: by the container a deploy observed, else by compose's
// <project>-<service>-<n> name, which also catches a replica the deploy did not record.
func matchStats(services []MachineService, stats []containerStat) []ServiceStat {
	byContainer := map[string]MachineService{}
	bySlugService := map[string]MachineService{}
	for _, sv := range services {
		if sv.ContainerName != "" {
			byContainer[sv.ContainerName] = sv
		}
		bySlugService[sv.Slug+"\x00"+sv.Service] = sv
	}
	sums := map[string]*ServiceStat{}
	for _, c := range stats {
		sv, ok := byContainer[c.Name]
		if !ok {
			sv, ok = composeReplica(c.Name, bySlugService)
		}
		if !ok || len(sv.Service) > statsMaxServiceName {
			continue
		}
		key := sv.StackID + "\x00" + sv.Service
		sum := sums[key]
		if sum == nil {
			sum = &ServiceStat{StackID: sv.StackID, Service: sv.Service}
			sums[key] = sum
		}
		sum.CPUMillicores += c.CPUMillicores
		sum.MemoryUsed += c.MemoryUsed
		sum.MemoryLimit += c.MemoryLimit
	}
	out := make([]ServiceStat, 0, len(sums))
	for _, key := range slices.Sorted(maps.Keys(sums)) {
		out = append(out, *sums[key])
	}
	return out
}

// composeReplica reads "<slug>-<service>-<n>" (or compose v1's underscores) against the machine's stacks and services.
func composeReplica(name string, bySlugService map[string]MachineService) (MachineService, bool) {
	base := replicaSuffix.ReplaceAllString(name, "")
	if base == name {
		return MachineService{}, false
	}
	for i := range len(base) {
		if base[i] != '-' && base[i] != '_' {
			continue
		}
		if sv, ok := bySlugService[base[:i]+"\x00"+base[i+1:]]; ok {
			return sv, true
		}
	}
	return MachineService{}, false
}

// StackStats is a stack's services' CPU and memory over a range, one slot per StepSeconds from From, each slot its
// worst minute and null where no sample reached it, with the deploys that started in the range.
type StackStats struct {
	From        time.Time       `json:"from"`
	StepSeconds int             `json:"step_seconds"`
	Services    []ServiceSeries `json:"services"`
	Deploys     []StatsDeploy   `json:"deploys"`
}

// ServiceSeries is one service's slots; MemoryLimit is its latest limit, the host's memory when it set none.
type ServiceSeries struct {
	Service       string   `json:"service"`
	CPUMillicores []*int64 `json:"cpu_millicores"`
	MemoryUsed    []*int64 `json:"memory_used"`
	MemoryLimit   int64    `json:"memory_limit"`
}

// StatsDeploy is a deploy marked on the chart.
type StatsDeploy struct {
	ID        string    `json:"id"`
	Status    Status    `json:"status"`
	Ref       string    `json:"ref,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// StackStatsOf reads the stack's services over the last hours, 1 to 168: minutes up to a day, 15-minute slots past it,
// folded to at most 360 points. The caller has already read the stack.
func (s *Service) StackStatsOf(ctx context.Context, stack *Stack, hours int) (*StackStats, error) {
	if hours < 1 || hours > statsMaxHours {
		return nil, fmt.Errorf("%w: hours must be 1 to %d", apperrs.ErrInvalid, statsMaxHours)
	}
	out := &StackStats{Services: []ServiceSeries{}, Deploys: []StatsDeploy{}}
	if s.stats == nil {
		return out, nil
	}
	grain := StatsMinute
	if time.Duration(hours)*time.Hour > statsMinuteKept {
		grain = StatsSlot
	}
	span := time.Duration(hours) * time.Hour
	step := max(grain, (span/statsMaxPoints+grain-1)/grain*grain)
	slots := int((span + step - 1) / step)
	end := s.now().UTC().Truncate(time.Minute).Add(time.Minute)
	out.From, out.StepSeconds = end.Add(-time.Duration(slots)*step), int(step/time.Second)
	rows, err := s.stats.repo.Stats(ctx, stack.ID, grain, out.From.Truncate(grain))
	if err != nil {
		return nil, fmt.Errorf("read stats of stack %s: %w", stack.ID, err)
	}
	out.Services = foldStats(rows, out.From, step, slots)
	deploys, err := s.repo.ListRecentByStackID(ctx, stack.ID, statsRecentDeploys)
	if err != nil {
		return nil, fmt.Errorf("list deploys of stack %s: %w", stack.ID, err)
	}
	for _, d := range slices.Backward(deploys) {
		if !d.CreatedAt.Before(out.From) {
			out.Deploys = append(out.Deploys, StatsDeploy{ID: d.ID, Status: d.Status, Ref: d.Ref, CreatedAt: d.CreatedAt})
		}
	}
	return out, nil
}

// foldStats puts each row in its slot, keeping each measure's highest; a slot row that starts before from lands in
// the first slot.
func foldStats(rows []StatsRow, from time.Time, step time.Duration, slots int) []ServiceSeries {
	series := map[string]*ServiceSeries{}
	for _, r := range rows {
		sr := series[r.Service]
		if sr == nil {
			sr = &ServiceSeries{Service: r.Service, CPUMillicores: make([]*int64, slots), MemoryUsed: make([]*int64, slots)}
			series[r.Service] = sr
		}
		i := min(max(0, int(r.Minute.Sub(from)/step)), slots-1)
		sr.CPUMillicores[i] = higher(sr.CPUMillicores[i], r.CPUMillicores)
		sr.MemoryUsed[i] = higher(sr.MemoryUsed[i], r.MemoryUsed)
		sr.MemoryLimit = r.MemoryLimit
	}
	out := make([]ServiceSeries, 0, len(series))
	for _, name := range slices.SortedFunc(maps.Keys(series), strings.Compare) {
		out = append(out, *series[name])
	}
	return out
}

func higher(slot *int64, v int64) *int64 {
	if slot == nil || v > *slot {
		return &v
	}
	return slot
}
