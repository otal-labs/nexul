package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// MachineShellJobs records the commands run on machines' runners.
type MachineShellJobs interface {
	shelljob.Store
	GetShellJob(ctx context.Context, id string) (*shelljob.Job, error)
	// ListMachineShellJobs pages a machine's jobs newest first, without output.
	ListMachineShellJobs(ctx context.Context, machineID string, w paging.Window) ([]shelljob.Job, int, error)
}

// MachineShells runs commands on a machine's runners: the WebSocket handler.
type MachineShells interface {
	RunMachineShell(ctx context.Context, runnerID string, run ShellRun, sink ShellSink) error
	CancelShell(ctx context.Context, jobID string) error
	OpenMachineTerminal(ctx context.Context, runnerID, id string, size shelljob.TerminalSize) (shelljob.TerminalStream, error)
	// ContainerRunner names the runner on a machine that takes what runs in its containers, "" when none is connected.
	ContainerRunner(machine string) string
	RunContainerShell(ctx context.Context, runnerID string, in shelljob.Container, run ShellRun, sink ShellSink) error
	OpenContainerTerminal(ctx context.Context, runnerID, id string, in shelljob.Container, size shelljob.TerminalSize) (shelljob.TerminalStream, error)
}

// WithShells wires commands on machines' runners (ADR 0209); unset, none run.
func (s *Service) WithShells(jobs MachineShellJobs, shells MachineShells) *Service {
	s.shellJobs, s.shells = jobs, shells
	s.shellQueue = shelljob.NewQueue(shelljob.Config{
		Store: jobs, Runners: machineRunners{s}, Event: machineShellJobEvent, Now: func() time.Time { return s.now() },
		StartError: machineShellStartError, Silent: "the runner did not say how the command ended",
	})
	s.terminals = shelljob.NewTerminals(shelljob.Config{
		Store: jobs, Event: machineShellJobEvent, Now: func() time.Time { return s.now() }, StartError: machineShellStartError,
	})
	return s
}

// DrainShells waits for the goroutines that hand queued commands to their runners.
func (s *Service) DrainShells() {
	if s.shellQueue != nil {
		s.shellQueue.Drain()
	}
}

// RunCommand records a command on runnerID, a machine's runner, and queues it; it returns the job at once, queued or
// already running. The runner's own opt-in, its install's --allow-shell, is the runner's to check, so a refusal there
// is a recorded job.
func (s *Service) RunCommand(ctx context.Context, runnerID string, in shelljob.Input) (*shelljob.Job, error) {
	if err := shelljob.Validate(&in); err != nil {
		return nil, err
	}
	rn, m, err := s.shellRunner(ctx, runnerID)
	if err != nil {
		return nil, err
	}
	if !m.ShellEnabled {
		return nil, fmt.Errorf("%w: commands from Nexul are off on machine %s; someone with Run commands on it turns them on under Runners", apperrs.ErrConflict, m.Name)
	}
	actor, _ := identity.ActorFromCtx(ctx)
	job := shelljob.Job{
		ID: ids.New(), RunnerID: rn.ID, MachineID: m.ID, RequesterID: actor.ID, Adapter: in.Adapter, Shell: in.Shell,
		Command: in.Command, Cwd: in.Cwd, TimeoutSeconds: int(in.Timeout.Seconds()), Status: shelljob.Queued,
		CreatedAt: s.now().UTC(),
	}
	if err := s.shellQueue.Add(ctx, job); err != nil {
		return nil, fmt.Errorf("record command on runner %s: %w", rn.Name, err)
	}
	return &job, nil
}

// shellRunner is runnerID with its machine, for a caller holding Run commands there. A personal runner, and one on a
// machine the caller can't see, is not found.
func (s *Service) shellRunner(ctx context.Context, runnerID string) (*Runner, *Machine, error) {
	if s.shellQueue == nil || s.machines == nil {
		return nil, nil, apperrs.Fatal(fmt.Errorf("%w: commands on machines are not wired", apperrs.ErrFatal))
	}
	notFound := fmt.Errorf("%w: runner %s; machine_list lists the runners", apperrs.ErrNotFound, runnerID)
	rn, err := s.repo.GetByID(ctx, runnerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, notFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get runner %s: %w", runnerID, err)
	}
	if rn.Personal() || rn.MachineID == "" {
		return nil, nil, notFound
	}
	err = s.requireMachine(ctx, rn.MachineID, permissions.MachinesShell)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, notFound
	}
	if err != nil {
		return nil, nil, err
	}
	m, err := s.machines.Get(ctx, rn.MachineID)
	if err != nil {
		return nil, nil, fmt.Errorf("get the machine of runner %s: %w", rn.Name, err)
	}
	return rn, m, nil
}

// ListShellJobs pages a machine's commands newest first, without output, for a caller holding Run commands there.
func (s *Service) ListShellJobs(ctx context.Context, machineID string, w paging.Window) ([]shelljob.Job, int, error) {
	if s.shellJobs == nil {
		return nil, 0, apperrs.Fatal(fmt.Errorf("%w: commands on machines are not wired", apperrs.ErrFatal))
	}
	if err := s.requireMachine(ctx, machineID, permissions.MachinesShell); err != nil {
		return nil, 0, err
	}
	jobs, total, err := s.shellJobs.ListMachineShellJobs(ctx, machineID, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("list commands on machine %s: %w", machineID, err)
	}
	return jobs, total, nil
}

// GetShellJob returns one command on a machine with its output, to a caller holding Run commands there; a computer's
// command, or one on a machine they can't see, is not found.
func (s *Service) GetShellJob(ctx context.Context, jobID string) (*shelljob.Job, error) {
	if s.shellJobs == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: commands on machines are not wired", apperrs.ErrFatal))
	}
	notFound := fmt.Errorf("%w: command %s", apperrs.ErrNotFound, jobID)
	job, err := s.shellJobs.GetShellJob(ctx, jobID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, notFound
	}
	if err != nil {
		return nil, fmt.Errorf("get command %s: %w", jobID, err)
	}
	if job.MachineID == "" {
		return nil, notFound
	}
	err = s.requireMachine(ctx, job.MachineID, permissions.MachinesShell)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	s.shellQueue.Overlay(job)
	return job, nil
}

// WaitShellJob waits for a command to end and returns it with its output; a ctx that ends first returns it as it is.
func (s *Service) WaitShellJob(ctx context.Context, jobID string) (*shelljob.Job, error) {
	if _, err := s.GetShellJob(ctx, jobID); err != nil {
		return nil, err
	}
	s.shellQueue.Wait(ctx, jobID)
	return s.GetShellJob(context.WithoutCancel(ctx), jobID)
}

// CancelShellJob stops a queued or running command on a machine.
func (s *Service) CancelShellJob(ctx context.Context, jobID string) (*shelljob.Job, error) {
	if _, err := s.GetShellJob(ctx, jobID); err != nil {
		return nil, err
	}
	s.terminals.Cancel(jobID, "")
	s.shellQueue.Cancel(ctx, jobID, "")
	return s.WaitShellJob(ctx, jobID)
}

// OpenShellOutput streams a command's output from its first line: live while it runs, what was kept once it ended.
func (s *Service) OpenShellOutput(ctx context.Context, jobID string) (containerlog.Feed, error) {
	job, err := s.GetShellJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return s.shellQueue.Open(*job), nil
}

// SetMachineShell turns commands from Nexul on or off for a machine's runners; off stops every command on it.
func (s *Service) SetMachineShell(ctx context.Context, machineID string, enabled bool) (*Machine, error) {
	if s.shellQueue == nil || s.machines == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: commands on machines are not wired", apperrs.ErrFatal))
	}
	if err := s.requireMachine(ctx, machineID, permissions.MachinesShell); err != nil {
		return nil, err
	}
	if err := s.machines.SetShell(ctx, machineID, enabled, machineUpdated(machineID)); err != nil {
		return nil, err
	}
	if !enabled {
		s.stopShells(ctx, func(job shelljob.Job) bool { return job.MachineID == machineID }, "commands from Nexul were turned off for this machine")
	}
	return s.machines.Get(ctx, machineID)
}

// shellAccessRetry is how soon a check of Run commands that could not be read is made again.
const shellAccessRetry = 5 * time.Second

// shellAccessWarnEvery is how many failed tries lie between two warnings, a minute of them.
const shellAccessWarnEvery = 12

// stopShells stops the live commands and terminals on machines that match picks, saying why.
func (s *Service) stopShells(ctx context.Context, match func(shelljob.Job) bool, why string) {
	if s.shellQueue == nil {
		return
	}
	s.shellQueue.CancelWhere(ctx, match, why)
	s.terminals.CancelWhere(match, why)
}

// RunShellAccess stops what a person runs on a machine once they no longer hold Run commands there, as a computer's
// share does. It asks after each commit changed announces, until ctx ends, and reads nothing while no command runs.
func (s *Service) RunShellAccess(ctx context.Context, changed func() <-chan struct{}) {
	unread := 0
	for {
		next := changed()
		wait := time.Duration(-1)
		err := s.stopRefusedShells(ctx)
		if err == nil {
			unread = 0
		}
		if err != nil {
			unread++
			wait = shellAccessRetry
		}
		// One failed read is retried in silence; while they go on, someone may be running commands they lost the right to.
		if unread%shellAccessWarnEvery == 2 {
			logging.FromCtx(ctx).Warn("whether people may still run commands on machines cannot be read; their commands go on", "tries", unread, "error", err)
		}
		if !wake.Sleep(ctx, wait, next) {
			return
		}
	}
}

// stopRefusedShells returns the last check it could not read: that stops nothing, since the person may well still hold
// Run commands, and is asked again.
func (s *Service) stopRefusedShells(ctx context.Context) error {
	if s.shellQueue == nil {
		return nil
	}
	type hold struct{ requester, machine, stack string }
	ran := map[hold][]string{}
	note := func(job shelljob.Job) bool {
		h := hold{job.RequesterID, job.MachineID, job.StackID}
		ran[h] = append(ran[h], job.ID)
		return false
	}
	s.shellQueue.Matching(note)
	s.terminals.Matching(note)
	var unread error
	for h, jobs := range ran {
		why, err := s.shellRefusal(ctx, h.requester, h.machine, h.stack)
		if err != nil {
			unread = err
			continue
		}
		if why != "" {
			// Only what ran before the read: a newer rule may allow what started since.
			s.stopShells(ctx, func(job shelljob.Job) bool { return slices.Contains(jobs, job.ID) }, why)
		}
	}
	return unread
}

// machineRunners hands queued commands to their machines' runners.
type machineRunners struct{ s *Service }

func (r machineRunners) Start(ctx context.Context, job shelljob.Job, run shelljob.Run, sink shelljob.Sink) error {
	what := ShellRun{ID: run.ID, Shell: run.Shell, Script: run.Command, Cwd: run.Cwd, Timeout: run.Timeout}
	if job.Container != "" {
		return r.s.shells.RunContainerShell(ctx, job.RunnerID, containerOf(job), what, JobSink(sink))
	}
	return r.s.shells.RunMachineShell(ctx, job.RunnerID, what, JobSink(sink))
}

func (r machineRunners) Cancel(ctx context.Context, jobID string) error {
	return r.s.shells.CancelShell(ctx, jobID)
}

// StillAllowed checks again, as a queued command reaches the front, that its machine takes commands and that whoever
// ran it still holds Run commands there.
func (r machineRunners) StillAllowed(ctx context.Context, job shelljob.Job) (shelljob.End, bool) {
	why, err := r.s.shellRefusal(ctx, job.RequesterID, job.MachineID, job.StackID)
	if err != nil {
		return shelljob.End{Status: shelljob.Failed, Error: "could not check the machine before running"}, false
	}
	if why != "" {
		return shelljob.End{Status: shelljob.Cancelled, Error: why}, false
	}
	return shelljob.End{}, true
}

// shellRefusal is why requesterID may run nothing on machineID now, or in a container of stackID there when it is set, ""
// when they may; an error answers neither.
func (s *Service) shellRefusal(ctx context.Context, requesterID, machineID, stackID string) (string, error) {
	m, err := s.machines.Get(ctx, machineID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "the machine was deleted", nil
	}
	if err != nil {
		return "", fmt.Errorf("get machine %s: %w", machineID, err)
	}
	if !m.ShellEnabled {
		return "commands from Nexul were turned off for this machine", nil
	}
	if s.creators == nil || requesterID == "" {
		return "", nil
	}
	held, err := s.creators.MachinePermissions(ctx, requesterID, machineID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return "", fmt.Errorf("read who may run commands on machine %s: %w", machineID, err)
	}
	if !slices.Contains(held, permissions.MachinesShell) {
		return "access revoked", nil
	}
	return s.stackRefusal(ctx, requesterID, stackID)
}

// machineShellStartError is what a command that never reached its runner says.
func machineShellStartError(err error) string {
	if errors.Is(err, ErrCannotOpenTerminal) {
		return "the runner is too old to open a terminal; it updates itself, then try again"
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return strings.TrimPrefix(err.Error(), apperrs.ErrConflict.Error()+": ")
	}
	if errors.Is(err, ErrCannotRunShell) {
		return "the runner is too old to run commands; it updates itself, then try again"
	}
	return "the runner is not connected"
}

// JobSink hands a runner's shell frames to a shell job queue in its own types.
func JobSink(sink shelljob.Sink) ShellSink {
	return jobSink{sink}
}

type jobSink struct{ sink shelljob.Sink }

func (j jobSink) Output(lines []ContainerLogLine) {
	out := make([]containerlog.Line, len(lines))
	for i, l := range lines {
		out[i] = containerlog.Line(l)
	}
	j.sink.Output(out)
}

func (j jobSink) Done(r ShellResult) {
	j.sink.Done(shelljob.End{Status: r.Status, ExitCode: r.ExitCode, Error: r.Error, Truncated: r.Truncated})
}

func machineShellJobEvent(job shelljob.Job) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicShellJobChanged, Payload: ShellJobChangedEvent{
		JobID: job.ID, RunnerID: job.RunnerID, MachineID: job.MachineID, UserID: job.RequesterID, Status: job.Status,
	}}
}
