package deploy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// LeftCopy is a machine a stack moved away from, where its containers may still run (ADR 0593).
type LeftCopy struct {
	StackID, Slug, Machine string
	// DeployID is the stack's newest first healthy deploy on another machine, whose log says what became of the copy.
	DeployID string
	// Since is when the first of those deploys was asked for: what is on Machine from later is not from before the move.
	Since time.Time
}

// LeftRepo keeps the copies that are still to be stopped.
type LeftRepo interface {
	// NoteLeft keeps each machine the stack was deployed to since it was last healthy on d's own, and forgets that one.
	NoteLeft(ctx context.Context, d *Deploy, slug string) error
	ListLeft(ctx context.Context) ([]LeftCopy, error)
	DropLeft(ctx context.Context, stackID, machine string) error
}

// LeftStopper is the runner seam that stops a stack's containers on from, unless that is the Docker it runs on now, to. It
// returns what was done, "" when nothing ran there.
type LeftStopper interface {
	StopLeft(ctx context.Context, from, to, stackID, slug string, age time.Duration) (string, error)
	// MayShareDocker reports whether two machines may be one host: false only when a runner on each says it has another Docker.
	MayShareDocker(ctx context.Context, a, b string) bool
}

// LeftContainers is what names a stack's containers in a route: a gateway of the machine they are on may lead to them by any of it.
type LeftContainers struct {
	StackID string
	// RowIDs are the ids Nexul keeps the containers under, and Names what Docker calls them.
	RowIDs, Names []string
	// Replicas are the names of a compose service's containers up to their number, which can differ on the old machine.
	Replicas []string
	// Services are the names compose services answer to on their own network.
	Services []string
	// HostPorts are the ports they open on the machine itself.
	HostPorts []string
	// Prefix is set when nothing but the slug is known any more: any name that begins with it may be the stack's.
	Prefix string
}

// leftWiring is what stopping left copies needs from outside, and the ones a runner has not answered for yet.
type leftWiring struct {
	repo   LeftRepo
	runner LeftStopper
	// served lists what goes dark when the stack's containers on machine stop.
	served func(ctx context.Context, machine string, left LeftContainers) ([]string, error)
	busy   sync.Map
	work   sync.WaitGroup
}

// SetLeftCopies wires the stop of what a moved stack left behind; unset, it goes on running.
func (s *Service) SetLeftCopies(repo LeftRepo, runner LeftStopper, served func(ctx context.Context, machine string, left LeftContainers) ([]string, error)) {
	s.left = &leftWiring{repo: repo, runner: runner, served: served}
}

// stopLeftAfter looks at what a healthy deploy leaves on the machines its stack moved away from.
func (s *Service) stopLeftAfter(ctx context.Context, deployID string) error {
	if s.left == nil {
		return nil
	}
	d, err := s.repo.GetByID(ctx, deployID)
	if err != nil || d.StackID == "" {
		return err
	}
	stack, err := s.stacks.GetByID(ctx, d.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get stack %s: %w", d.StackID, err)
	}
	if err := s.left.repo.NoteLeft(ctx, d, stack.Slug); err != nil {
		return err
	}
	return s.stopLeft(ctx, deployID)
}

// StopLeftCopies tries again what waited for a runner, one of which has just connected.
func (s *Service) StopLeftCopies(ctx context.Context) error {
	if s.left == nil {
		return nil
	}
	return s.stopLeft(ctx, "")
}

// stopLeft stops the copies that can be. Why one can't yet is said once, in the log of the deploy that found it, after.
func (s *Service) stopLeft(ctx context.Context, after string) error {
	copies, err := s.left.repo.ListLeft(ctx)
	if err != nil {
		return err
	}
	log := logging.FromCtx(ctx)
	// A runner takes minutes over a slow stop, which nothing else on the bus may wait for.
	ctx = context.WithoutCancel(ctx)
	for _, c := range copies {
		key := c.StackID + " " + c.Machine
		if _, busy := s.left.busy.LoadOrStore(key, true); busy {
			continue
		}
		s.left.work.Add(1)
		logging.Go(log, "stop a left copy", func() {
			defer s.left.work.Done()
			defer s.left.busy.Delete(key)
			if err := s.stopLeftCopy(ctx, c, c.DeployID == after); err != nil {
				log.Warn("left copy not stopped", "stack_id", c.StackID, "machine", c.Machine, "error", err)
			}
		})
	}
	return nil
}

func (s *Service) stopLeftCopy(ctx context.Context, c LeftCopy, say bool) error {
	d, err := s.repo.GetByID(ctx, c.DeployID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.left.repo.DropLeft(ctx, c.StackID, c.Machine)
	}
	if err != nil {
		return err
	}
	holder, err := s.stacks.GetBySlugAndMachine(ctx, c.Slug, c.Machine)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("get stack %s on %s: %w", c.Slug, c.Machine, err)
	}
	if err == nil && holder.ID == c.StackID {
		return nil // it moved back; its next healthy deploy there forgets this
	}
	if err == nil {
		return s.leftDone(ctx, d, c, "the old copy goes on running, since another stack there is named "+c.Slug+" now")
	}
	left, err := s.leftContainers(ctx, c)
	if err != nil {
		return err
	}
	served, err := s.left.served(ctx, c.Machine, left)
	if err != nil {
		return fmt.Errorf("what stack %s still serves on %s: %w", c.StackID, c.Machine, err)
	}
	if len(served) > 0 {
		return s.sayLeft(ctx, say, d, c, "the old copy goes on running, since visitors still reach it there: "+strings.Join(served, ", ")+". Once a gateway on "+d.Target+" serves that, the next deploy stops the old copy")
	}
	done, err := s.left.runner.StopLeft(ctx, c.Machine, d.Target, c.StackID, c.Slug, s.now().Sub(c.Since))
	if err != nil {
		return errors.Join(err, s.sayLeft(ctx, say, d, c, "the old copy goes on running for now: "+httpx.Message(err)+". It is tried again when a runner connects, and at the next deploy"))
	}
	return s.leftDone(ctx, d, c, done)
}

func (s *Service) leftContainers(ctx context.Context, c LeftCopy) (LeftContainers, error) {
	left := LeftContainers{StackID: c.StackID, Names: []string{c.Slug}}
	rows, err := s.services.ListByStack(ctx, c.StackID)
	if err != nil {
		return left, fmt.Errorf("list the containers of stack %s: %w", c.StackID, err)
	}
	if len(rows) == 0 {
		left.Prefix = c.Slug + "-" // the stack is deleted, and its rows with it
	}
	for _, row := range rows {
		left.RowIDs, left.Services = append(left.RowIDs, row.ID), append(left.Services, row.Name)
		left.Replicas = append(left.Replicas, c.Slug+"-"+row.Name+"-")
		for _, p := range row.Ports {
			if host, _, published := strings.Cut(p, ":"); published {
				left.HostPorts = append(left.HostPorts, host)
			}
		}
		if row.ContainerName != "" {
			left.Names = append(left.Names, row.ContainerName)
		}
	}
	return left, nil
}

// leftDone forgets a copy once the deploy's log has what became of it.
func (s *Service) leftDone(ctx context.Context, d *Deploy, c LeftCopy, what string) error {
	if err := s.sayLeft(ctx, what != "", d, c, what); err != nil {
		return err
	}
	return s.left.repo.DropLeft(ctx, c.StackID, c.Machine)
}

func (s *Service) sayLeft(ctx context.Context, say bool, d *Deploy, c LeftCopy, what string) error {
	if !say {
		return nil
	}
	return s.SayAfter(ctx, d, "On "+c.Machine+", which the stack moved away from: "+what+".")
}

// SayAfter adds a line to the log of a deploy that ended, for what followed from it.
func (s *Service) SayAfter(ctx context.Context, d *Deploy, text string) error {
	line := LogLine{TS: s.now().UnixMilli(), Phase: "deploy", Text: text}
	if err := s.repo.AppendLogLines(ctx, d.ID, []LogLine{line}, s.updatedEvent(d, d.Status)); err != nil {
		return fmt.Errorf("append deploy %s log: %w", d.ID, err)
	}
	return nil
}
