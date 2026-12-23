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
	StopLeft(ctx context.Context, from, to, slug string, age time.Duration) (string, error)
}

// leftWiring is what stopping left copies needs from outside, and the ones a runner has not answered for yet.
type leftWiring struct {
	repo   LeftRepo
	runner LeftStopper
	// through lists the hostnames that go dark when the stack's containers on machine stop.
	through func(ctx context.Context, stackID, machine string) ([]string, error)
	busy    sync.Map
	work    sync.WaitGroup
}

// SetLeftCopies wires the stop of what a moved stack left behind; unset, it goes on running.
func (s *Service) SetLeftCopies(repo LeftRepo, runner LeftStopper, through func(ctx context.Context, stackID, machine string) ([]string, error)) {
	s.left = &leftWiring{repo: repo, runner: runner, through: through}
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
	hostnames, err := s.left.through(ctx, c.StackID, c.Machine)
	if err != nil {
		return fmt.Errorf("hostnames of stack %s through %s: %w", c.StackID, c.Machine, err)
	}
	if len(hostnames) > 0 {
		return s.sayLeft(ctx, say, d, c, "the old copy goes on running, since "+strings.Join(hostnames, ", ")+" is served through the gateway there; once a gateway on "+d.Target+" serves it, the next deploy stops the old copy")
	}
	done, err := s.left.runner.StopLeft(ctx, c.Machine, d.Target, c.Slug, s.now().Sub(c.Since))
	if err != nil {
		return errors.Join(err, s.sayLeft(ctx, say, d, c, "the old copy goes on running for now: "+httpx.Message(err)+". It is tried again when a runner connects, and at the next deploy"))
	}
	return s.leftDone(ctx, d, c, done)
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
	line := LogLine{TS: s.now().UnixMilli(), Phase: "deploy", Text: "On " + c.Machine + ", which the stack moved away from: " + what + "."}
	if err := s.repo.AppendLogLines(ctx, d.ID, []LogLine{line}, s.updatedEvent(d, d.Status)); err != nil {
		return fmt.Errorf("append deploy %s log: %w", d.ID, err)
	}
	return nil
}
