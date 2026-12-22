package runner

import (
	"context"
	"errors"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// WithStacks wires whether the caller on ctx may open a stack, which what runs in its containers is held to while it
// runs (ADR 0480); unset, nothing runs in a container.
func (s *Service) WithStacks(open func(ctx context.Context, stackID string) error) *Service {
	s.openStack = open
	return s
}

// OpenContainerTerminal records a terminal inside in and opens it, for a caller holding Run commands on its machine who
// may open its stack; it is attached to as any machine's terminal (ADR 0480).
func (s *Service) OpenContainerTerminal(ctx context.Context, in shelljob.Container, size shelljob.TerminalSize) (*shelljob.Job, error) {
	job, err := s.containerJob(ctx, in)
	if err != nil {
		return nil, err
	}
	return s.terminals.Open(ctx, job, size, func(ctx context.Context, job shelljob.Job, size shelljob.TerminalSize) (shelljob.TerminalStream, error) {
		return s.shells.OpenContainerTerminal(ctx, job.RunnerID, job.ID, containerOf(job), size)
	})
}

// RunContainerCommand records a command to run inside where and queues it, under OpenContainerTerminal's rights.
func (s *Service) RunContainerCommand(ctx context.Context, where shelljob.Container, in shelljob.Input) (*shelljob.Job, error) {
	if in.Shell != "" || in.Cwd != "" {
		return nil, fmt.Errorf("%w: a command in a container runs by its sh in the image's own folder; leave out shell and cwd, and write cd or bash -c in the command", apperrs.ErrInvalid)
	}
	if err := shelljob.Validate(&in); err != nil {
		return nil, err
	}
	job, err := s.containerJob(ctx, where)
	if err != nil {
		return nil, err
	}
	job.Adapter, job.Command, job.TimeoutSeconds, job.Status = in.Adapter, in.Command, int(in.Timeout.Seconds()), shelljob.Queued
	if err := s.shellQueue.Add(ctx, job); err != nil {
		return nil, fmt.Errorf("record command in container %s: %w", where.Name, err)
	}
	return &job, nil
}

// containerJob checks the caller may run something inside in and starts its record: the machine's Run commands, opening
// the stack, and the machine's switch. The runner's own switch is the runner's to check.
func (s *Service) containerJob(ctx context.Context, in shelljob.Container) (shelljob.Job, error) {
	if s.shellQueue == nil || s.machines == nil || s.openStack == nil {
		return shelljob.Job{}, apperrs.Fatal(fmt.Errorf("%w: commands in containers are not wired", apperrs.ErrFatal))
	}
	if err := s.openStack(ctx, in.StackID); err != nil {
		return shelljob.Job{}, err
	}
	unseen := fmt.Errorf("%w: machine %s, where the stack runs; running anything in its containers takes Run commands on it", apperrs.ErrNotFound, in.Machine)
	m, err := s.machines.GetByName(ctx, in.Machine)
	if errors.Is(err, apperrs.ErrNotFound) {
		return shelljob.Job{}, unseen
	}
	if err != nil {
		return shelljob.Job{}, fmt.Errorf("get machine %s: %w", in.Machine, err)
	}
	err = s.requireMachine(ctx, m.ID, permissions.MachinesShell)
	if errors.Is(err, apperrs.ErrNotFound) {
		return shelljob.Job{}, unseen
	}
	if err != nil {
		return shelljob.Job{}, err
	}
	if !m.ShellEnabled {
		return shelljob.Job{}, fmt.Errorf("%w: commands from Nexul are off on machine %s; someone with Run commands on it turns them on under Runners", apperrs.ErrConflict, m.Name)
	}
	runnerID := s.shells.ContainerRunner(m.Name)
	if runnerID == "" {
		return shelljob.Job{}, fmt.Errorf("%w: no runner on machine %s is connected", apperrs.ErrConflict, m.Name)
	}
	actor, _ := identity.ActorFromCtx(ctx)
	return shelljob.Job{
		ID: ids.New(), RunnerID: runnerID, MachineID: m.ID, RequesterID: actor.ID, CreatedAt: s.now().UTC(),
		StackID: in.StackID, StackName: in.StackName, Container: in.Name, StackSlug: in.StackSlug, Mask: in.Mask,
	}, nil
}

// containerOf is the container a live job runs in.
func containerOf(job shelljob.Job) shelljob.Container {
	return shelljob.Container{StackID: job.StackID, StackName: job.StackName, StackSlug: job.StackSlug, Name: job.Container}
}

// mayHoldTerminal is the check a terminal's socket stays open under: its record's, and opening the stack for one inside
// a container.
func (s *Service) mayHoldTerminal(ctx context.Context, jobID string) error {
	job, err := s.GetShellJob(ctx, jobID)
	if err != nil || job.StackID == "" {
		return err
	}
	return s.openStack(ctx, job.StackID)
}

// stackRefusal is why requesterID may run nothing in stackID's containers now, "" when they may or none is meant.
func (s *Service) stackRefusal(ctx context.Context, requesterID, stackID string) (string, error) {
	if stackID == "" {
		return "", nil
	}
	err := s.openStack(identity.WithActor(ctx, identity.Actor{ID: requesterID}), stackID)
	if err == nil {
		return "", nil
	}
	if errors.Is(err, apperrs.ErrNotFound) || permissions.Refused(err) {
		return "the stack was deleted or can no longer be opened", nil
	}
	return "", fmt.Errorf("read who may open stack %s: %w", stackID, err)
}
