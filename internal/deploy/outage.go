package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// Internal bus topics the runner domain feeds from Docker's event stream; consumed here, never part of the catalog.
const (
	TopicRunnerContainerEvent  = "runner.container_event"
	TopicRunnerContainerStates = "runner.container_states"
)

// Docker container actions a machine runner forwards.
const (
	containerDie   = "die"
	containerOOM   = "oom"
	containerStart = "start"
	containerKill  = "kill"
	containerStop  = "stop"
)

// Container states a runner's snapshot reports; every other state is left out of it.
const (
	snapshotRunning = "running"
	snapshotExited  = "exited"
)

// outageSteady is how long a restarted container must stay up before its outage is over.
const outageSteady = 60 * time.Second

// Windows in which a die is read against the event before it: Docker emits kill (and stop) for an API-requested stop
// and oom for a memory kill ahead of the die, and the kernel's own OOM kill emits no kill.
const (
	oomWindow  = 10 * time.Second
	stopWindow = 30 * time.Second
)

// outageCloseTimeout bounds the write a recovery timer makes outside any request.
const outageCloseTimeout = 10 * time.Second

// Outage is one stretch of a service being down: from its container dying non-zero or being OOM-killed until it has
// stayed running; a restart loop is one outage whose RestartCount grows.
type Outage struct {
	ID           string     `json:"id"`
	StackID      string     `json:"stack_id"`
	Service      string     `json:"service"`
	Container    string     `json:"container"`
	StartedAt    time.Time  `json:"started_at"`
	ExitCode     int        `json:"exit_code"`
	OOM          bool       `json:"oom"`
	RestartCount int        `json:"restart_count"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	// PageCount is how many on-call pages it sent, PagedAt when the last one went and PagedUserID to whom (ADR 0390).
	PageCount   int       `json:"-"`
	PagedAt     time.Time `json:"-"`
	PagedUserID string    `json:"-"`
}

// OutageEvent is the service.container_stopped and service.container_recovered payload. It carries no output lines:
// event payloads are stored, and container output is read live (ADR 0091).
type OutageEvent struct {
	WorkspaceID  string     `json:"workspace_id,omitempty" jsonschema:"The workspace of the stack's project; empty for an instance stack."`
	ProjectID    string     `json:"project_id,omitempty" jsonschema:"The stack's project; empty for an instance stack."`
	StackID      string     `json:"stack_id" jsonschema:"The stack the service belongs to."`
	StackName    string     `json:"stack_name" jsonschema:"The stack's name."`
	Service      string     `json:"service" jsonschema:"The service's name in the stack; read its output with stack_get and logs for this service."`
	Container    string     `json:"container" jsonschema:"The container's name on the machine."`
	Machine      string     `json:"machine" jsonschema:"The machine the stack runs on."`
	OutageID     string     `json:"outage_id" jsonschema:"The outage this event opens or closes."`
	ExitCode     int        `json:"exit_code" jsonschema:"The exit code of the last crash; 0 when only an out-of-memory kill was seen so far."`
	OOM          bool       `json:"oom" jsonschema:"True when the kernel killed the container for running out of memory."`
	RestartCount int        `json:"restart_count" jsonschema:"How many more times the container crashed after the first."`
	StartedAt    time.Time  `json:"started_at" jsonschema:"When the service went down."`
	EndedAt      *time.Time `json:"ended_at,omitempty" jsonschema:"When the service was steady again; sent only with service.container_recovered."`
	Removed      bool       `json:"removed,omitempty" jsonschema:"True when it didn't come back: a deploy took the service out of the stack."`
	Finished     bool       `json:"finished,omitempty" jsonschema:"True when it is a job that ran to its end: it exited 0 and Docker restarts it only when it fails."`
}

// outageEnd is how an outage ended: its service is steady again, a deploy took it out of the stack, or it is a job that finished.
type outageEnd int

const (
	outageRecovered outageEnd = iota
	outageRemoved
	outageFinished
)

// containerEvent mirrors the runner's container event independently (ADR 0017).
type containerEvent struct {
	Machine   string `json:"machine"`
	Container string `json:"container"`
	Project   string `json:"project,omitempty"`
	Service   string `json:"service,omitempty"`
	Action    string `json:"action"`
	ExitCode  int    `json:"exit_code,omitempty"`
	// Done is a die that ended a job. A runner that does not say leaves it out, and the job's outage stays open.
	Done bool `json:"done,omitempty"`
	// At is when it happened, in seconds by the machine's clock.
	At int64 `json:"at,omitempty"`
}

// containerStates mirrors the runner's snapshot of a machine's containers.
type containerStates struct {
	Machine string           `json:"machine"`
	States  []containerState `json:"states"`
	// Step of Total are the frames of one whole report; both zero when States is not all the machine has, or an older runner sent it.
	Step  int `json:"step,omitempty"`
	Total int `json:"total,omitempty"`
}

type containerState struct {
	Container  string `json:"container"`
	Project    string `json:"project,omitempty"`
	Service    string `json:"service,omitempty"`
	State      string `json:"state"`
	ExitCode   int    `json:"exit_code,omitempty"`
	OOM        bool   `json:"oom,omitempty"`
	FinishedAt int64  `json:"finished_at,omitempty"`
	// UpMS is how long it had been running, 0 from a runner that does not say.
	UpMS int64 `json:"up_ms,omitempty"`
	// Stopped is an exited one that somebody stopped. A runner that does not say leaves such a one out.
	Stopped bool `json:"stopped,omitempty"`
	// Done is an exited job that finished.
	Done bool `json:"done,omitempty"`
	// Health is a running one's, empty without a healthcheck or from an older runner; HealthMS is how long it has been unhealthy.
	Health       string `json:"health,omitempty"`
	HealthMS     int64  `json:"health_ms,omitempty"`
	HealthOutput string `json:"health_output,omitempty"`
}

// recovery is one pending timer; a fired timer that is no longer the registered one was superseded. Machine and container are
// set on one that waits for an unhealthy container's episode to open.
type recovery struct {
	timer              *time.Timer
	machine, container string
}

// SetOutageRepo wires outage storage; unset, container events are ignored and no stack has outages.
func (s *Service) SetOutageRepo(r OutageRepo) {
	s.outages = r
	s.recoveries = map[string]*recovery{}
	s.containerMarks = map[string]time.Time{}
	s.crashed = map[string]map[string]bool{}
}

// OpenOutages lists the stack's services that are down. The caller has already read the stack.
func (s *Service) OpenOutages(ctx context.Context, stackID string) ([]*Outage, error) {
	if s.outages == nil {
		return nil, nil
	}
	open, err := s.outages.ListOpenByStack(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list open outages of stack %s: %w", stackID, err)
	}
	return open, nil
}

// HandleContainerEvent is the runner.container_event consumer: a death opens the service's outage unless a kill or stop
// asked for it, a start begins the steady-state wait that ends it. An OOM kill only marks the container, since the
// kernel may have killed a child and left the container running; the death that follows is the outage.
func (s *Service) HandleContainerEvent(ctx context.Context, ev eventbus.Event) error {
	var p containerEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicRunnerContainerEvent, err))
	}
	if s.outages == nil {
		return nil
	}
	s.outageMu.Lock()
	defer s.outageMu.Unlock()
	stack, service, busy, err := s.outageTarget(ctx, p.Machine, p.Project, p.Container, p.Service)
	if err != nil || stack == nil {
		return err
	}
	if busy && p.Action == containerDie {
		return s.containerGone(ctx, stack, p.Container, DegradedReplaced)
	}
	if busy {
		return nil
	}
	switch p.Action {
	case containerStart:
		delete(s.containerMarks, markKey(containerKill, stack.ID, p.Container))
		delete(s.containerMarks, markKey(containerStop, stack.ID, p.Container))
		s.containerMarks[markKey(containerStart, stack.ID, p.Container)] = s.machineTime(p.At)
		if err := s.setStopped(ctx, stack, p.Container, time.Time{}); err != nil {
			return err
		}
		return s.containerStarted(ctx, stack, service, p.Container)
	case containerOOM, containerKill, containerStop:
		s.markContainer(p.Action, stack.ID, p.Container)
	case containerDie:
		s.markContainer(containerDie, stack.ID, p.Container)
		stopped, err := s.stoppedOnPurpose(ctx, stack.ID, s.now())
		if err != nil {
			return err
		}
		if stopped {
			return s.containerGone(ctx, stack, p.Container, DegradedStopped)
		}
		return s.containerStopped(ctx, stack, service, p)
	}
	return nil
}

func markKey(kind, stackID, container string) string { return kind + "/" + stackID + "/" + container }

// markContainer remembers an event that colours the die after it, dropping marks too old for any die to read.
func (s *Service) markContainer(kind, stackID, container string) {
	now := s.now()
	for k, at := range s.containerMarks {
		if now.Sub(at) > stopWindow {
			delete(s.containerMarks, k)
		}
	}
	s.containerMarks[markKey(kind, stackID, container)] = now
}

// marked consumes the mark of a kind on a container and says whether it is still within window.
func (s *Service) marked(kind, stackID, container string, window time.Duration) bool {
	key := markKey(kind, stackID, container)
	at, ok := s.containerMarks[key]
	delete(s.containerMarks, key)
	return ok && s.now().Sub(at) <= window
}

// HandleContainerStates is the runner.container_states consumer: a runner's report of what its containers are now
// settles what the event stream missed while it was disconnected, and changes nothing the stream already settled.
func (s *Service) HandleContainerStates(ctx context.Context, ev eventbus.Event) error {
	var p containerStates
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicRunnerContainerStates, err))
	}
	if s.outages == nil {
		return nil
	}
	s.outageMu.Lock()
	defer s.outageMu.Unlock()
	degraded, err := s.degradedOn(ctx, p.Machine)
	if err != nil {
		return err
	}
	copies, running := map[string]*Stack{}, map[string]bool{}
	for _, st := range p.States {
		stack, service, busy, err := s.outageTarget(ctx, p.Machine, st.Project, st.Container, st.Service)
		if err != nil {
			return err
		}
		if stack == nil {
			continue
		}
		if !busy {
			if stack.DerivedFrom != "" && st.State == snapshotRunning {
				copies[stack.ID], running[st.Container] = stack, true
			}
			if err := s.settleState(ctx, stack, service, st); err != nil {
				return err
			}
		}
		if err := s.settleHealth(ctx, stack, service, st, degraded[healthKey(stack.ID, st.Container)]); err != nil {
			return err
		}
	}
	return errors.Join(s.settleGone(ctx, p, degraded), s.settleSleeps(ctx, copies, running))
}

// outageTarget finds the stack and service a container belongs to on a machine: by compose project, else by the
// container's own name for a run stack, and names the service as the stack's own rows do. It answers nil for a container Nexul did not deploy, and busy for a stack
// with a deploy under way, whose recreated containers are not crashes.
func (s *Service) outageTarget(ctx context.Context, machine, project, container, service string) (stack *Stack, name string, busy bool, err error) {
	if machine == "" {
		return nil, "", false, nil
	}
	slug := project
	if slug == "" {
		slug = container
	}
	stack, err = s.stacks.GetBySlugAndMachine(ctx, slug, machine)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, fmt.Errorf("find stack %s on %s: %w", slug, machine, err)
	}
	if busy, err = s.repo.HasActive(ctx, stack.ID); err != nil {
		return nil, "", false, fmt.Errorf("check deploys of stack %s: %w", stack.ID, err)
	}
	if name, err = s.serviceName(ctx, stack, container, service); err != nil {
		return nil, "", false, err
	}
	return stack, name, busy, nil
}

// serviceName is the name the stack's service rows give a container: an imported compose stack names its rows after
// the containers, a deployed one after the compose service, so the compose label is only the answer for a container
// no row holds yet.
func (s *Service) serviceName(ctx context.Context, stack *Stack, container, label string) (string, error) {
	rows, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return "", fmt.Errorf("list services of stack %s: %w", stack.ID, err)
	}
	if i := slices.IndexFunc(rows, func(c *Container) bool { return c.ContainerName == container }); i >= 0 {
		return rows[i].Name, nil
	}
	if label == "" {
		return stack.Slug, nil
	}
	return label, nil
}

// machineTime is a second of a machine's clock, or now when its runner did not say.
func (s *Service) machineTime(sec int64) time.Time {
	if sec <= 0 {
		return s.now().UTC()
	}
	return time.Unix(sec, 0).UTC()
}

// serviceRow is the stack's service that container is of, nil for one no row holds: a deploy lists one container of a service
// that runs in several.
func (s *Service) serviceRow(ctx context.Context, stack *Stack, container string) (*Container, error) {
	rows, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list services of stack %s: %w", stack.ID, err)
	}
	if i := slices.IndexFunc(rows, func(c *Container) bool { return c.ContainerName == container }); i >= 0 {
		return rows[i], nil
	}
	return nil, nil
}

// setStopped notes that somebody stopped the container at at, or with a zero time that it runs.
func (s *Service) setStopped(ctx context.Context, stack *Stack, container string, at time.Time) error {
	row, err := s.serviceRow(ctx, stack, container)
	if err != nil || row == nil || row.StoppedAt.IsZero() == at.IsZero() {
		return err
	}
	return s.services.SetStopped(ctx, row.ID, at, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicServiceStatusChanged, Payload: ServiceStatusChangedEvent{
		StackID: stack.ID, ServiceID: row.ID, Service: row.Name, Stopped: !at.IsZero(),
	}})
}

// seenStopped reports whether a container found exited is one somebody stopped while its runner was connected. Docker keeps
// nothing that tells it from a crash, for one without a restart policy; one started since has gone down later.
func (s *Service) seenStopped(ctx context.Context, stack *Stack, st containerState) (bool, error) {
	row, err := s.serviceRow(ctx, stack, st.Container)
	return err == nil && row != nil && st.FinishedAt > 0 && !row.StoppedAt.IsZero() && st.FinishedAt <= row.StoppedAt.Unix(), err
}

func (s *Service) containerStopped(ctx context.Context, stack *Stack, service string, p containerEvent) error {
	s.cancelWait(recoveryKey(stack.ID, service))
	oom := s.marked(containerOOM, stack.ID, p.Container, oomWindow)
	asked := s.marked(containerKill, stack.ID, p.Container, stopWindow)
	asked = s.marked(containerStop, stack.ID, p.Container, stopWindow) || asked
	by := DegradedStopped
	if !asked && p.ExitCode != 0 {
		by = DegradedCrashed
	}
	if err := s.containerGone(ctx, stack, p.Container, by); err != nil {
		return err
	}
	if asked {
		if m := s.crashed[recoveryKey(stack.ID, service)]; m != nil {
			m[p.Container] = true
		}
		return s.setStopped(ctx, stack, p.Container, s.machineTime(p.At))
	}
	if p.Done {
		return s.jobFinished(ctx, stack, service, p.Container)
	}
	if p.ExitCode == 0 {
		return nil
	}
	open, err := s.outages.GetOpen(ctx, stack.ID, service)
	if err == nil {
		return s.continueOutage(ctx, open, p, oom)
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("get open outage of %s: %w", service, err)
	}
	return s.openOutage(ctx, stack, &Outage{
		ID: ids.New(), StackID: stack.ID, Service: service, Container: p.Container,
		StartedAt: s.now().UTC(), ExitCode: p.ExitCode, OOM: oom,
	})
}

// crashedOf is the containers that crashed during open. Kept in memory: after a restart it starts from the one the outage names,
// and the machine's next report adds the others.
func (s *Service) crashedOf(open *Outage) map[string]bool {
	key := recoveryKey(open.StackID, open.Service)
	if s.crashed[key] == nil {
		s.crashed[key] = map[string]bool{open.Container: false}
	}
	return s.crashed[key]
}

// crashOver notes that a container that crashed during open was started again.
func (s *Service) crashOver(open *Outage, container string) {
	if crashed := s.crashedOf(open); hasKey(crashed, container) {
		crashed[container] = true
	}
}

// noteCrashed reads into open, nil for none, what a report says of one container of its service.
func (s *Service) noteCrashed(open *Outage, st containerState) {
	if open == nil {
		return
	}
	if st.State == snapshotRunning {
		s.crashOver(open, st.Container)
		return
	}
	if st.ExitCode != 0 || st.OOM {
		s.crashedOf(open)[st.Container] = false
	}
}

func hasKey(m map[string]bool, key string) bool {
	_, ok := m[key]
	return ok
}

// jobFinished ends the outage of a job that crashed before and has now run to its end: nothing will start it again, so no steady
// wait could ever end it. A job that runs in several containers is down until the last of them that crashed is over it.
func (s *Service) jobFinished(ctx context.Context, stack *Stack, service, container string) error {
	open, err := s.outages.GetOpen(ctx, stack.ID, service)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get open outage of %s: %w", service, err)
	}
	crashed := s.crashedOf(open)
	if !hasKey(crashed, container) {
		return nil
	}
	delete(crashed, container)
	if len(crashed) == 0 {
		return s.closeOutage(ctx, stack, open, outageFinished)
	}
	for _, name := range slices.Sorted(maps.Keys(crashed)) {
		if !crashed[name] {
			open.Container = name
			return s.outages.Update(ctx, open)
		}
	}
	s.armRecovery(stack, open, outageSteady)
	return nil
}

// continueOutage records another crash on an open outage without announcing it again.
func (s *Service) continueOutage(ctx context.Context, open *Outage, p containerEvent, oom bool) error {
	s.crashedOf(open)[p.Container] = false
	open.Container = p.Container
	open.OOM = open.OOM || oom
	open.RestartCount++
	open.ExitCode = p.ExitCode
	if err := s.outages.Update(ctx, open); err != nil {
		return fmt.Errorf("update outage %s: %w", open.ID, err)
	}
	return nil
}

func (s *Service) openOutage(ctx context.Context, stack *Stack, o *Outage) error {
	evt, err := s.outageEvent(ctx, TopicContainerStopped, stack, o, outageRecovered)
	if err != nil {
		return err
	}
	if err := s.outages.Open(ctx, o, evt); err != nil {
		return fmt.Errorf("open outage of %s: %w", o.Service, err)
	}
	return nil
}

func (s *Service) containerStarted(ctx context.Context, stack *Stack, service, container string) error {
	open, err := s.outages.GetOpen(ctx, stack.ID, service)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get open outage of %s: %w", service, err)
	}
	s.crashOver(open, container)
	s.armRecovery(stack, open, outageSteady)
	return nil
}

// settleState applies one reported container to its service: one that runs steadily ends an open outage, an exit that no
// outage holds yet opens one unless the service has been up since it happened.
func (s *Service) settleState(ctx context.Context, stack *Stack, service string, st containerState) error {
	if stopped, err := s.settleStopped(ctx, stack, st); err != nil || stopped {
		return err
	}
	if st.Done {
		return s.jobFinished(ctx, stack, service, st.Container)
	}
	open, err := s.outages.GetOpen(ctx, stack.ID, service)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("get open outage of %s: %w", service, err)
	}
	s.noteCrashed(open, st)
	if st.State == snapshotRunning && open != nil {
		return s.settleRunning(ctx, stack, open, st)
	}
	if st.State != snapshotExited || open != nil || (st.ExitCode == 0 && !st.OOM) {
		return nil
	}
	finished := time.Unix(st.FinishedAt, 0).UTC()
	if st.FinishedAt <= 0 {
		finished = s.now().UTC()
	}
	last, err := s.outages.LatestEnd(ctx, stack.ID, service)
	if err != nil {
		return fmt.Errorf("get last outage end of %s: %w", service, err)
	}
	if !finished.After(last) {
		return nil
	}
	return s.openOutage(ctx, stack, &Outage{
		ID: ids.New(), StackID: stack.ID, Service: service, Container: st.Container,
		StartedAt: finished, ExitCode: st.ExitCode, OOM: st.OOM,
	})
}

// settleStopped notes a service reported stopped by hand, or running again, unless the event stream has told of the opposite
// since the report was read. It answers whether the container is one somebody stopped, and so no crash.
func (s *Service) settleStopped(ctx context.Context, stack *Stack, st containerState) (bool, error) {
	if st.State == snapshotRunning {
		if s.diedSince(stack, st) {
			return false, nil
		}
		return false, s.setStopped(ctx, stack, st.Container, time.Time{})
	}
	if asleep, err := s.stoppedOnPurpose(ctx, stack.ID, time.Unix(st.FinishedAt, 0)); err != nil || asleep {
		return asleep, err
	}
	if !st.Stopped {
		return s.seenStopped(ctx, stack, st)
	}
	// By the machine's clock, both of them.
	if started, ok := s.containerMarks[markKey(containerStart, stack.ID, st.Container)]; ok && st.FinishedAt <= started.Unix() {
		return true, nil
	}
	return true, s.setStopped(ctx, stack, st.Container, s.machineTime(st.FinishedAt))
}

// diedSince reports whether the container has died since the report that has it running was read.
func (s *Service) diedSince(stack *Stack, st containerState) bool {
	up := time.Duration(st.UpMS) * time.Millisecond
	died, dead := s.containerMarks[markKey(containerDie, stack.ID, st.Container)]
	return up > 0 && dead && s.now().Add(-up).Before(died)
}

// settleRunning ends an open outage whose container is reported running, once it has been up for the steady wait. A report
// read before the container's last death can be handled after it, and says nothing about now.
func (s *Service) settleRunning(ctx context.Context, stack *Stack, open *Outage, st containerState) error {
	up := time.Duration(st.UpMS) * time.Millisecond
	if s.diedSince(stack, st) {
		return nil
	}
	if up > 0 && up < outageSteady {
		s.armRecovery(stack, open, outageSteady-up)
		return nil
	}
	s.cancelWait(recoveryKey(stack.ID, open.Service))
	return s.closeOutage(ctx, stack, open, outageRecovered)
}

func (s *Service) closeOutage(ctx context.Context, stack *Stack, open *Outage, how outageEnd) error {
	end := s.now().UTC()
	open.EndedAt = &end
	evt, err := s.outageEvent(ctx, TopicContainerRecovered, stack, open, how)
	if err != nil {
		return err
	}
	over, err := s.overEvents(ctx, stack, open, how)
	if err != nil {
		return err
	}
	if err := s.outages.Close(ctx, open.ID, end, append(over, evt)...); err != nil {
		return fmt.Errorf("close outage %s: %w", open.ID, err)
	}
	delete(s.crashed, recoveryKey(open.StackID, open.Service))
	return nil
}

func recoveryKey(stackID, service string) string { return stackID + "/" + service }

// armRecovery starts the steady-state wait for an open outage, replacing one already running; left is what remains of it.
func (s *Service) armRecovery(stack *Stack, open *Outage, left time.Duration) {
	s.waitFor(recoveryKey(stack.ID, open.Service), left, func(ctx context.Context) error {
		open, err := s.outages.GetOpen(ctx, stack.ID, open.Service)
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return s.closeOutage(ctx, stack, open, outageRecovered)
	})
}

// waitFor runs done, which holds outageMu, once d has passed, unless the key's wait is replaced or cancelled before.
func (s *Service) waitFor(key string, d time.Duration, done func(context.Context) error) {
	s.cancelWait(key)
	r := &recovery{}
	r.timer = time.AfterFunc(d, func() {
		defer logging.Recover(nil, "container wait")
		s.outageMu.Lock()
		defer s.outageMu.Unlock()
		if s.recoveries[key] != r {
			return
		}
		delete(s.recoveries, key)
		ctx, cancel := context.WithTimeout(context.Background(), outageCloseTimeout)
		defer cancel()
		if err := done(ctx); err != nil {
			slog.Warn("what a container was waited on for failed", "wait", key, "error", err)
		}
	})
	s.recoveries[key] = r
}

// cancelWait drops a pending wait, such as the recovery of a service whose container died or whose outage ended another way.
func (s *Service) cancelWait(key string) {
	r, ok := s.recoveries[key]
	if !ok {
		return
	}
	r.timer.Stop()
	delete(s.recoveries, key)
}

// recoverAfterDeploy starts the steady-state wait for every open outage of a stack whose deploy came up healthy: the
// deploy recreated the containers while their events were held back, so no start would ever begin it. A service the deploy
// took out of the stack, or a job that ran to its end in it, has nothing left to wait for, so its outage ends there.
func (s *Service) recoverAfterDeploy(ctx context.Context, stackID string, p DeployStatusChangedEvent) error {
	s.outageMu.Lock()
	defer s.outageMu.Unlock()
	open, err := s.outages.ListOpenByStack(ctx, stackID)
	if err != nil || len(open) == 0 {
		return err
	}
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", stackID, err)
	}
	whole := len(p.Services) > 0 && !p.ServicesPartial
	var errs []error
	for _, o := range open {
		there := slices.DeleteFunc(slices.Clone(p.Services), func(svc ObservedService) bool { return svc.Name != o.Service && svc.ContainerName != o.Container })
		if len(there) == 0 && whole {
			s.cancelWait(recoveryKey(stack.ID, o.Service))
			errs = append(errs, s.closeOutage(ctx, stack, o, outageRemoved))
			continue
		}
		if whole && !slices.ContainsFunc(there, func(svc ObservedService) bool { return !svc.Done }) {
			s.cancelWait(recoveryKey(stack.ID, o.Service))
			errs = append(errs, s.closeOutage(ctx, stack, o, outageFinished))
			continue
		}
		if slices.ContainsFunc(there, func(svc ObservedService) bool {
			return svc.Status == string(ServiceStatusRunning) || svc.Status == string(ServiceStatusHealthy)
		}) {
			s.armRecovery(stack, o, outageSteady)
		}
	}
	return errors.Join(errs...)
}

// outageEvent builds the outbox row announcing o, written in the same transaction as the outage itself.
func (s *Service) outageEvent(ctx context.Context, topic string, stack *Stack, o *Outage, how outageEnd) (eventbus.OutboxEvent, error) {
	workspaceID, err := s.stackWorkspace(ctx, stack)
	if err != nil {
		return eventbus.OutboxEvent{}, err
	}
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: OutageEvent{
		WorkspaceID: workspaceID, ProjectID: stack.ProjectID, StackID: stack.ID, StackName: stack.Name,
		Service: o.Service, Container: o.Container, Machine: stack.Machine, OutageID: o.ID,
		ExitCode: o.ExitCode, OOM: o.OOM, RestartCount: o.RestartCount, StartedAt: o.StartedAt, EndedAt: o.EndedAt,
		Removed: how == outageRemoved, Finished: how == outageFinished,
	}}, nil
}

// stackWorkspace is the workspace of the stack's project, "" for an instance stack.
func (s *Service) stackWorkspace(ctx context.Context, stack *Stack) (string, error) {
	if stack.ProjectID == "" || s.projects == nil {
		return "", nil
	}
	id, err := s.projects.WorkspaceOf(ctx, stack.ProjectID)
	if err != nil {
		return "", fmt.Errorf("find workspace of project %s: %w", stack.ProjectID, err)
	}
	return id, nil
}
