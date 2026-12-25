package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// degradedAfter is how long a container must have been unhealthy before its episode opens.
	degradedAfter = 2 * time.Minute
	// healthOutputRunes is how much of a healthcheck's output an episode keeps.
	healthOutputRunes = 500
)

// The health a runner reports of a container that decides anything; any other, or none, says it was replaced or started again.
const (
	healthHealthy   = "healthy"
	healthUnhealthy = "unhealthy"
)

// How a degraded episode ended.
const (
	DegradedHealthy  = "healthy"
	DegradedStopped  = "stopped"
	DegradedCrashed  = "crashed"
	DegradedReplaced = "replaced"
)

// degradedEnds is how an episode's timeline words an end that is no recovery.
var degradedEnds = map[string]string{
	DegradedStopped: "The container was stopped", DegradedCrashed: "The container crashed", DegradedReplaced: "The container was replaced",
}

// Degraded is one stretch of a container that runs while its healthcheck fails, from when it turned unhealthy (ADR 0601).
type Degraded struct {
	ID        string    `json:"id"`
	StackID   string    `json:"stack_id"`
	Service   string    `json:"service"`
	Container string    `json:"container"`
	StartedAt time.Time `json:"started_at"`
	// Output is the start of what the healthcheck last printed, for a reader with stacks:logs.
	Output  string     `json:"output,omitempty"`
	EndedAt *time.Time `json:"ended_at,omitempty"`
	EndedBy string     `json:"ended_by,omitempty"`
}

// DegradedEvent is the service.degraded_started and service.degraded_ended payload. Like an outage's it carries no output.
type DegradedEvent struct {
	WorkspaceID string     `json:"workspace_id,omitempty" jsonschema:"The workspace of the stack's project; empty for an instance stack."`
	ProjectID   string     `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
	StackID     string     `json:"stack_id" jsonschema:"The stack the service belongs to."`
	StackName   string     `json:"stack_name" jsonschema:"The stack's name."`
	Service     string     `json:"service" jsonschema:"The service's name in the stack."`
	Container   string     `json:"container" jsonschema:"The container's name on the machine."`
	Machine     string     `json:"machine" jsonschema:"The machine the stack runs on."`
	EpisodeID   string     `json:"episode_id" jsonschema:"The episode this event opens or closes; stack_get with episode reads it."`
	StartedAt   time.Time  `json:"started_at" jsonschema:"When the container turned unhealthy."`
	EndedAt     *time.Time `json:"ended_at,omitempty" jsonschema:"When it ended; sent only with service.degraded_ended."`
	EndedBy     string     `json:"ended_by,omitempty" enum:"healthy,stopped,crashed,replaced" jsonschema:"How it ended: the container is healthy again, was stopped, crashed (service.container_stopped tells of that), or was replaced or started again. Sent only with service.degraded_ended."`
}

// DegradedRepo stores degraded episodes; opening and closing write their events in the same transaction.
type DegradedRepo interface {
	// Open inserts an episode; a container has at most one open, a second is ErrConflict.
	Open(ctx context.Context, d *Degraded, evts ...eventbus.OutboxEvent) error
	SetOutput(ctx context.Context, id, output string) error
	// Close ends an open episode, ErrNotFound when it is over already.
	Close(ctx context.Context, id string, endedAt time.Time, by string, evts ...eventbus.OutboxEvent) error
	ListOpenByStack(ctx context.Context, stackID string) ([]*Degraded, error)
	// ListOpenByMachine lists the open episodes of every stack on machine.
	ListOpenByMachine(ctx context.Context, machine string) ([]*Degraded, error)
}

// SetDegradedRepo wires degraded episodes; unset, a container's health is ignored.
func (s *Service) SetDegradedRepo(r DegradedRepo) {
	s.degraded = r
	s.reports = map[string]*machineReport{}
}

// OpenDegraded lists the stack's containers whose healthcheck fails, without its output for a caller who may not read the
// stack's logs. The caller has already read the stack.
func (s *Service) OpenDegraded(ctx context.Context, stack *Stack) ([]*Degraded, error) {
	if s.degraded == nil {
		return []*Degraded{}, nil
	}
	open, err := s.degraded.ListOpenByStack(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	return open, s.hideHealthOutput(ctx, stack, open...)
}

func (s *Service) hideHealthOutput(ctx context.Context, stack *Stack, episodes ...*Degraded) error {
	if len(episodes) == 0 {
		return nil
	}
	reads, err := allowed(s.requireStack(ctx, stack, permissions.StacksLogs))
	if err != nil || reads {
		return err
	}
	for _, d := range episodes {
		d.Output = ""
	}
	return nil
}

// machineReport is one whole report of a machine's containers while its frames come in: the last step seen, and who runs.
type machineReport struct {
	step    int
	running map[string]bool
}

func healthKey(stackID, container string) string { return "health/" + stackID + "/" + container }

// settleHealth applies one reported container's health. It holds during a deploy too, as a health that changed then is not told
// again; only an episode's opening waits for the deploy. open is the container's open episode, nil for none.
func (s *Service) settleHealth(ctx context.Context, stack *Stack, service string, st containerState, open *Degraded) error {
	if s.degraded == nil || (st.State == snapshotRunning && s.diedSince(stack, st)) {
		return nil
	}
	if st.State != snapshotRunning {
		return s.endGone(ctx, stack, service, st.Container, open)
	}
	if open != nil && st.runsSince(s.now(), open.StartedAt) {
		s.cancelWait(healthKey(stack.ID, st.Container))
		if err := s.endDegraded(ctx, stack, open, DegradedReplaced); err != nil {
			return err
		}
		open = nil
	}
	return s.settleRunningHealth(ctx, stack, service, st, open)
}

func (s *Service) settleRunningHealth(ctx context.Context, stack *Stack, service string, st containerState, open *Degraded) error {
	key := healthKey(stack.ID, st.Container)
	_, waits := s.recoveries[key]
	switch {
	case st.Health == healthUnhealthy && open != nil:
		s.cancelWait(key)
		return s.noteOutput(ctx, open, st.HealthOutput)
	case st.Health == healthUnhealthy && !waits:
		lasted := time.Duration(st.HealthMS) * time.Millisecond
		s.waitDegraded(&Degraded{
			StackID: stack.ID, Service: service, Container: st.Container, StartedAt: s.now().Add(-lasted).UTC(), Output: st.HealthOutput,
		}, stack.Machine, degradedAfter-lasted)
	case st.Health == healthUnhealthy:
	case st.Health == healthHealthy && open != nil:
		if !waits {
			s.waitFor(key, outageSteady, func(ctx context.Context) error { return s.endDegraded(ctx, stack, open, DegradedHealthy) })
		}
	default:
		s.cancelWait(key)
		if open != nil {
			return s.endDegraded(ctx, stack, open, DegradedReplaced)
		}
	}
	return nil
}

// runsSince reports whether the container was started well after at, so what was so at that moment was of the one before it. An
// episode opens two minutes in, so the margin, for a report handled late, hides no replacement.
func (st containerState) runsSince(now, at time.Time) bool {
	// 1 is a runner that knows it runs and not for how long.
	return st.UpMS > 1 && now.Add(-time.Duration(st.UpMS)*time.Millisecond).After(at.Add(outageSteady))
}

// endGone ends the episode of a container a report has exited: its service's outage takes over when it has one.
func (s *Service) endGone(ctx context.Context, stack *Stack, service, container string, open *Degraded) error {
	s.cancelWait(healthKey(stack.ID, container))
	if open == nil {
		return nil
	}
	_, err := s.outages.GetOpen(ctx, stack.ID, service)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.endDegraded(ctx, stack, open, DegradedStopped)
	}
	if err != nil {
		return fmt.Errorf("get open outage of %s: %w", service, err)
	}
	return s.endDegraded(ctx, stack, open, DegradedCrashed)
}

// waitDegraded opens d after wait unless the container turns healthy or goes first. A deploy under way, an outage of the same
// container or a failed write holds it back for another two minutes.
func (s *Service) waitDegraded(d *Degraded, machine string, wait time.Duration) {
	key := healthKey(d.StackID, d.Container)
	s.waitFor(key, wait, func(ctx context.Context) error {
		held, err := s.openDegraded(ctx, d)
		if held || err != nil {
			s.waitDegraded(d, machine, degradedAfter)
		}
		return err
	})
	s.recoveries[key].machine, s.recoveries[key].container = machine, d.Container
}

// openDegraded opens d, or answers held when it has to wait. A runner that is away can't say the container is still unhealthy,
// so nothing opens then: its report on connecting starts the wait again, from the same moment.
func (s *Service) openDegraded(ctx context.Context, d *Degraded) (held bool, err error) {
	stack, err := s.stacks.GetByID(ctx, d.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get stack %s: %w", d.StackID, err)
	}
	if s.machineOnline != nil && !s.reporting(stack) {
		return false, nil
	}
	if held, err := s.heldBack(ctx, d); err != nil || held {
		return held, err
	}
	last, err := s.outages.LatestEnd(ctx, stack.ID, d.Service)
	if err != nil {
		return false, fmt.Errorf("get last outage end of %s: %w", d.Service, err)
	}
	d.ID = ids.New()
	if last.After(d.StartedAt) {
		d.StartedAt = last
	}
	evt, err := s.degradedEvent(ctx, TopicDegradedStarted, stack, d)
	if err != nil {
		return false, err
	}
	if err := s.degraded.Open(ctx, d, evt); err != nil && !errors.Is(err, apperrs.ErrConflict) {
		return false, err
	}
	return false, nil
}

// heldBack is whether a deploy of the stack or an outage of the container keeps d from opening.
func (s *Service) heldBack(ctx context.Context, d *Degraded) (bool, error) {
	busy, err := s.repo.HasActive(ctx, d.StackID)
	if err != nil || busy {
		return busy, err
	}
	down, err := s.outages.GetOpen(ctx, d.StackID, d.Service)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get open outage of %s: %w", d.Service, err)
	}
	return down.Container == d.Container, nil
}

func (s *Service) noteOutput(ctx context.Context, open *Degraded, output string) error {
	if output == "" || output == open.Output {
		return nil
	}
	return s.degraded.SetOutput(ctx, open.ID, output)
}

func (s *Service) endDegraded(ctx context.Context, stack *Stack, open *Degraded, by string) error {
	end := s.now().UTC()
	open.EndedAt, open.EndedBy = &end, by
	evt, err := s.degradedEvent(ctx, TopicDegradedEnded, stack, open)
	if err != nil {
		return err
	}
	if err := s.degraded.Close(ctx, open.ID, end, by, evt); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	return nil
}

// containerGone ends what a container's health had begun once its process is gone.
func (s *Service) containerGone(ctx context.Context, stack *Stack, container, by string) error {
	if s.degraded == nil {
		return nil
	}
	s.cancelWait(healthKey(stack.ID, container))
	open, err := s.degraded.ListOpenByStack(ctx, stack.ID)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(open, func(d *Degraded) bool { return d.Container == container }); i >= 0 {
		return s.endDegraded(ctx, stack, open[i], by)
	}
	return nil
}

// degradedOn is the open episodes of a machine's stacks, by healthKey.
func (s *Service) degradedOn(ctx context.Context, machine string) (map[string]*Degraded, error) {
	out := map[string]*Degraded{}
	if s.degraded == nil {
		return out, nil
	}
	open, err := s.degraded.ListOpenByMachine(ctx, machine)
	if err != nil {
		return nil, err
	}
	for _, d := range open {
		out[healthKey(d.StackID, d.Container)] = d
	}
	return out, nil
}

// settleGone ends the episodes, and drops the waits, of containers that a whole report of their machine does not have running:
// they went while no runner watched. open is what was open before the report's last frame.
func (s *Service) settleGone(ctx context.Context, p containerStates, open map[string]*Degraded) error {
	if s.degraded == nil || p.Total == 0 {
		return nil
	}
	report := s.reports[p.Machine]
	if p.Step == 1 {
		report = &machineReport{running: map[string]bool{}}
		s.reports[p.Machine] = report
	}
	if report == nil || p.Step != report.step+1 {
		delete(s.reports, p.Machine)
		return nil
	}
	report.step = p.Step
	for _, st := range p.States {
		report.running[st.Container] = report.running[st.Container] || st.State == snapshotRunning
	}
	if p.Step < p.Total {
		return nil
	}
	delete(s.reports, p.Machine)
	for key, r := range s.recoveries {
		if r.machine == p.Machine && !report.running[r.container] {
			s.cancelWait(key)
		}
	}
	var errs []error
	for _, d := range open {
		if d.EndedAt == nil && !report.running[d.Container] {
			errs = append(errs, s.endUnseen(ctx, d))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) endUnseen(ctx context.Context, d *Degraded) error {
	stack, err := s.stacks.GetByID(ctx, d.StackID)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", d.StackID, err)
	}
	s.cancelWait(healthKey(d.StackID, d.Container))
	return s.endDegraded(ctx, stack, d, DegradedStopped)
}

// MaskHealthOutput is what a healthcheck of a container printed as it may be kept, "" when no stack of the machine has the
// container or its values can't be read.
func (s *Service) MaskHealthOutput(ctx context.Context, machine, project, container, text string) string {
	stack, err := s.stacks.GetBySlugAndMachine(ctx, cmp.Or(project, container), machine)
	if err != nil {
		if !errors.Is(err, apperrs.ErrNotFound) {
			slog.WarnContext(ctx, "a healthcheck's output is dropped: its stack could not be read", "container", container, "error", err)
		}
		return ""
	}
	return healthOutput(stack, text)
}

// healthOutput is what a healthcheck printed as it may be kept: the stack's values hidden as in its logs, on one line, cut
// short. Docker and the runner cut it before, maybe inside a value, so the start of one at its end goes too.
func healthOutput(stack *Stack, text string) string {
	if stack.EnvLost { // its values could not be hidden
		return ""
	}
	for _, value := range stack.Env {
		for n := min(len(value)-1, len(text)); n > 3; n-- {
			if strings.HasSuffix(text, value[:n]) {
				text = text[:len(text)-n]
				break
			}
		}
	}
	return cutRunes(strings.Join(strings.Fields(terminalMask(stack.Env).Replace(text)), " "), healthOutputRunes)
}

// degradedEvent builds the outbox row announcing d, written in the same transaction as the episode itself.
func (s *Service) degradedEvent(ctx context.Context, topic string, stack *Stack, d *Degraded) (eventbus.OutboxEvent, error) {
	workspaceID, err := s.stackWorkspace(ctx, stack)
	if err != nil {
		return eventbus.OutboxEvent{}, err
	}
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: DegradedEvent{
		WorkspaceID: workspaceID, ProjectID: stack.ProjectID, StackID: stack.ID, StackName: stack.Name, Service: d.Service, Container: d.Container,
		Machine: stack.Machine, EpisodeID: d.ID, StartedAt: d.StartedAt, EndedAt: d.EndedAt, EndedBy: d.EndedBy,
	}}, nil
}
