package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// TopicMachineMetrics carries a machine runner's host sample from the socket handler to the use-case; never in the catalog.
	TopicMachineMetrics = "runner.machine_metrics"
	// TopicMetricsSampled says a machine has a new minute of samples, so its chart refetches.
	TopicMetricsSampled = "machine.metrics_sampled"
	// TopicThresholdCrossed and TopicThresholdRecovered open and close a machine's disk episode.
	TopicThresholdCrossed   = "machine.threshold_crossed"
	TopicThresholdRecovered = "machine.threshold_recovered"
)

const (
	// metricsRetention is how long a machine's samples are kept; at one a minute that caps a machine at 10,080 rows.
	metricsRetention = 7 * 24 * time.Hour
	// DiskLimitPercent and DiskWindowMinutes are the disk rule: every minute of the window over the limit opens an
	// episode, every minute of one at or under it closes the episode.
	DiskLimitPercent  = 85.0
	DiskWindowMinutes = 10
	// metricsMaxSlots is the most points a chart read returns; a longer range reads each slot's worst minute.
	metricsMaxSlots = 24 * 60
	metricsMaxHours = 7 * 24
)

// MetricSample is a machine's stored sample for one minute.
type MetricSample struct {
	Minute time.Time `json:"minute"`
	HostSample
}

// MachineMetricsEvent is one sample a machine runner sent, stamped with its connection's machine.
type MachineMetricsEvent struct {
	MachineID string     `json:"machine_id"`
	Sample    HostSample `json:"sample"`
}

// MetricsSampledEvent names a machine with a new sample; the numbers ride along for a client that draws them.
type MetricsSampledEvent struct {
	MachineID         string    `json:"machine_id" jsonschema:"The machine sampled; the frame reaches only people who see it."`
	Minute            time.Time `json:"minute" jsonschema:"The minute the sample is stored under."`
	DiskUsedPercent   float64   `json:"disk_used_percent" jsonschema:"How full the machine's root file system is, in percent."`
	MemoryUsedPercent *float64  `json:"memory_used_percent,omitempty" jsonschema:"How much of its memory is in use, in percent; absent when the host reports none."`
}

// ThresholdEvent is the machine.threshold_crossed and machine.threshold_recovered payload.
type ThresholdEvent struct {
	MachineID     string     `json:"machine_id" jsonschema:"The machine whose disk crossed the rule."`
	MachineName   string     `json:"machine_name" jsonschema:"The machine's name."`
	Metric        string     `json:"metric" enum:"disk" jsonschema:"What crossed: disk, the machine's root file system."`
	UsedPercent   float64    `json:"used_percent" jsonschema:"How full it was at the minute the rule tripped, or recovered."`
	LimitPercent  float64    `json:"limit_percent" jsonschema:"The limit, in percent."`
	WindowMinutes int        `json:"window_minutes" jsonschema:"How many minutes in a row the rule reads."`
	StartedAt     time.Time  `json:"started_at" jsonschema:"When the rule tripped."`
	EndedAt       *time.Time `json:"ended_at,omitempty" jsonschema:"When the disk was back under the limit; sent only with machine.threshold_recovered."`
}

// MachineMetrics is a machine's chart over a range, one slot per StepSeconds from From, each the slot's worst minute;
// null is a slot no sample reached.
type MachineMetrics struct {
	MachineID         string        `json:"machine_id"`
	From              time.Time     `json:"from"`
	StepSeconds       int           `json:"step_seconds"`
	DiskUsedPercent   []*float64    `json:"disk_used_percent"`
	MemoryUsedPercent []*float64    `json:"memory_used_percent"`
	Latest            *MetricSample `json:"latest"`
	DiskAlert         bool          `json:"disk_alert"`
	DiskAlertSince    *time.Time    `json:"disk_alert_since,omitempty"`
	DiskLimitPercent  float64       `json:"disk_limit_percent"`
	DiskWindowMinutes int           `json:"disk_window_minutes"`
}

// MetricsRepo persists machines' samples and their disk rule.
type MetricsRepo interface {
	// AddSample stores the machine's sample for minute, replacing one already there, and drops its samples before
	// keepFrom in the same transaction.
	AddSample(ctx context.Context, machineID string, minute time.Time, s HostSample, keepFrom time.Time) error
	// Samples returns the machine's samples from the given minute on, oldest first.
	Samples(ctx context.Context, machineID string, from time.Time) ([]MetricSample, error)
	// SetDiskAlert switches the machine's disk rule; off also ends an open episode, with no event. ErrNotFound for no machine.
	SetDiskAlert(ctx context.Context, machineID string, enabled bool) error
	// OpenDiskAlert marks the disk over the rule since at and writes evt, only when the rule is on and no episode is open.
	OpenDiskAlert(ctx context.Context, machineID string, at time.Time, evt eventbus.OutboxEvent) error
	// CloseDiskAlert ends the open episode and writes evt, only when one is open.
	CloseDiskAlert(ctx context.Context, machineID string, evt eventbus.OutboxEvent) error
}

// WithMetrics wires sample storage; unset, samples are dropped and no machine has a chart.
func (s *Service) WithMetrics(r MetricsRepo) *Service {
	s.metrics = r
	return s
}

// HandleMachineMetrics is the runner.machine_metrics consumer: it stores the sample under the current minute, says so
// live, and checks the disk rule.
func (s *Service) HandleMachineMetrics(ctx context.Context, ev eventbus.Event) error {
	var p MachineMetricsEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicMachineMetrics, err))
	}
	if p.MachineID == "" || p.Sample.DiskTotal <= 0 {
		return apperrs.Fatal(fmt.Errorf("%w: %s needs a machine and a disk total", apperrs.ErrInvalid, TopicMachineMetrics))
	}
	return s.recordMetrics(ctx, p.MachineID, p.Sample)
}

func (s *Service) recordMetrics(ctx context.Context, machineID string, sample HostSample) error {
	if s.metrics == nil || s.machines == nil {
		return nil
	}
	m, err := s.machines.Get(ctx, machineID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get machine %s: %w", machineID, err)
	}
	minute := s.now().UTC().Truncate(time.Minute)
	if err := s.metrics.AddSample(ctx, m.ID, minute, sample, minute.Add(-metricsRetention)); err != nil {
		return fmt.Errorf("store sample of machine %s: %w", m.Name, err)
	}
	if s.bus != nil {
		evt := MetricsSampledEvent{MachineID: m.ID, Minute: minute, DiskUsedPercent: diskPercent(sample), MemoryUsedPercent: memoryPercent(sample)}
		if err := s.bus.Publish(ctx, TopicMetricsSampled, evt); err != nil {
			return fmt.Errorf("announce sample of machine %s: %w", m.Name, err)
		}
	}
	return s.evaluateDisk(ctx, m, minute)
}

// evaluateDisk opens an episode when every minute of the window is over the limit and closes one when every minute is
// at or under it; a window with a minute missing does neither.
func (s *Service) evaluateDisk(ctx context.Context, m *Machine, minute time.Time) error {
	if !m.DiskAlert {
		return nil
	}
	samples, err := s.metrics.Samples(ctx, m.ID, minute.Add(-(DiskWindowMinutes-1)*time.Minute))
	if err != nil {
		return fmt.Errorf("read disk window of machine %s: %w", m.Name, err)
	}
	if len(samples) < DiskWindowMinutes {
		return nil
	}
	over, under := 0, 0
	for _, smp := range samples {
		if diskPercent(smp.HostSample) > DiskLimitPercent {
			over++
			continue
		}
		under++
	}
	used := diskPercent(samples[len(samples)-1].HostSample)
	if m.DiskAlertSince == nil && over == len(samples) {
		evt := s.thresholdEvent(TopicThresholdCrossed, m, used, minute, nil)
		return s.metrics.OpenDiskAlert(ctx, m.ID, minute, evt)
	}
	if m.DiskAlertSince != nil && under == len(samples) {
		evt := s.thresholdEvent(TopicThresholdRecovered, m, used, *m.DiskAlertSince, &minute)
		return s.metrics.CloseDiskAlert(ctx, m.ID, evt)
	}
	return nil
}

func (s *Service) thresholdEvent(topic string, m *Machine, used float64, started time.Time, ended *time.Time) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: ThresholdEvent{
		MachineID: m.ID, MachineName: m.Name, Metric: "disk", UsedPercent: used, LimitPercent: DiskLimitPercent,
		WindowMinutes: DiskWindowMinutes, StartedAt: started, EndedAt: ended,
	}}
}

// SetMachineDiskAlert switches a machine's disk rule on or off; off ends an open episode without telling anyone.
func (s *Service) SetMachineDiskAlert(ctx context.Context, machineID string, enabled bool) (*Machine, error) {
	if s.metrics == nil || s.machines == nil {
		return nil, fmt.Errorf("%w: machine metrics are not configured", apperrs.ErrConflict)
	}
	if err := s.requireMachine(ctx, machineID, permissions.MachinesWrite); err != nil {
		return nil, err
	}
	if err := s.metrics.SetDiskAlert(ctx, machineID, enabled); err != nil {
		return nil, fmt.Errorf("set disk alert of machine %s: %w", machineID, err)
	}
	return s.machines.Get(ctx, machineID)
}

// MachineMetrics reads a machine's chart over the last hours, 1 to 168.
func (s *Service) MachineMetrics(ctx context.Context, machineID string, hours int) (*MachineMetrics, error) {
	if s.metrics == nil || s.machines == nil {
		return nil, fmt.Errorf("%w: machine metrics are not configured", apperrs.ErrConflict)
	}
	if hours < 1 || hours > metricsMaxHours {
		return nil, fmt.Errorf("%w: hours must be 1 to %d", apperrs.ErrInvalid, metricsMaxHours)
	}
	if err := s.requireMachine(ctx, machineID, permissions.MachinesSee); err != nil {
		return nil, err
	}
	m, err := s.machines.Get(ctx, machineID)
	if err != nil {
		return nil, err
	}
	step := (hours*60 + metricsMaxSlots - 1) / metricsMaxSlots
	slots := (hours*60 + step - 1) / step
	from := s.now().UTC().Truncate(time.Minute).Add(time.Minute - time.Duration(slots*step)*time.Minute)
	samples, err := s.metrics.Samples(ctx, m.ID, from)
	if err != nil {
		return nil, fmt.Errorf("read samples of machine %s: %w", m.Name, err)
	}
	out := &MachineMetrics{
		MachineID: m.ID, From: from, StepSeconds: step * 60, DiskUsedPercent: make([]*float64, slots),
		MemoryUsedPercent: make([]*float64, slots), DiskAlert: m.DiskAlert, DiskAlertSince: m.DiskAlertSince,
		DiskLimitPercent: DiskLimitPercent, DiskWindowMinutes: DiskWindowMinutes,
	}
	for i := range samples {
		smp := samples[i]
		slot := int(smp.Minute.Sub(from)/time.Minute) / step
		if slot < 0 || slot >= slots {
			continue
		}
		out.DiskUsedPercent[slot] = worse(out.DiskUsedPercent[slot], new(diskPercent(smp.HostSample)))
		out.MemoryUsedPercent[slot] = worse(out.MemoryUsedPercent[slot], memoryPercent(smp.HostSample))
		out.Latest = &smp
	}
	return out, nil
}

// worse keeps the higher of a slot's percent so far and a minute's, either of which may be missing.
func worse(slot, minute *float64) *float64 {
	if slot == nil || (minute != nil && *minute > *slot) {
		return minute
	}
	return slot
}

func diskPercent(s HostSample) float64 {
	return roundPercent(float64(s.DiskUsed) * 100 / float64(s.DiskTotal))
}

// memoryPercent is nil for a host that reports no memory.
func memoryPercent(s HostSample) *float64 {
	if s.MemoryTotal <= 0 {
		return nil
	}
	return new(roundPercent(float64(s.MemoryUsed) * 100 / float64(s.MemoryTotal)))
}

func roundPercent(p float64) float64 {
	return math.Round(p*10) / 10
}
