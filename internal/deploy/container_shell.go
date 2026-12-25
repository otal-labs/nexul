package deploy

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// ContainerShells is the runner seam that runs what a person asks inside a stack's container. It takes Run commands on
// the container's machine and records it with that machine's commands (ADR 0480).
type ContainerShells interface {
	OpenContainerTerminal(ctx context.Context, in shelljob.Container, size shelljob.TerminalSize) (*shelljob.Job, error)
	RunContainerCommand(ctx context.Context, where shelljob.Container, in shelljob.Input) (*shelljob.Job, error)
}

// SetContainerShells wires terminals and commands inside containers; unset, none open.
func (s *Service) SetContainerShells(c ContainerShells) { s.shells = c }

// OpenTerminal opens a terminal inside a service's container for a caller who may open the stack and holds Run commands on
// its machine.
func (s *Service) OpenTerminal(ctx context.Context, stackID, service string, size shelljob.TerminalSize) (*shelljob.Job, error) {
	in, err := s.runningIn(ctx, stackID, service)
	if err != nil {
		return nil, err
	}
	return s.shells.OpenContainerTerminal(ctx, in, size)
}

// RunCommand queues one command inside a service's container, under OpenTerminal's rights.
func (s *Service) RunCommand(ctx context.Context, stackID, service string, in shelljob.Input) (*shelljob.Job, error) {
	where, err := s.runningIn(ctx, stackID, service)
	if err != nil {
		return nil, err
	}
	return s.shells.RunContainerCommand(ctx, where, in)
}

// runningIn is the container of a service as the last deploy or import recorded it, never as a caller names it. A stack
// moved to another machine and not deployed there still has its containers on the old one.
func (s *Service) runningIn(ctx context.Context, stackID, service string) (shelljob.Container, error) {
	stack, err := s.StackFor(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return shelljob.Container{}, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if s.shells == nil {
		return shelljob.Container{}, fmt.Errorf("%w: no runner can run commands in containers", apperrs.ErrRetryable)
	}
	if err := stack.requireEnv(); err != nil { // its values could not be masked
		return shelljob.Container{}, err
	}
	moved, err := s.movedFrom(ctx, stack)
	if err != nil {
		return shelljob.Container{}, err
	}
	if moved != "" {
		return shelljob.Container{}, fmt.Errorf("%w: the stack moved from %s to %s and has not deployed there yet", apperrs.ErrConflict, moved, stack.Machine)
	}
	name, err := s.containerOf(ctx, stack, service)
	if err != nil {
		return shelljob.Container{}, err
	}
	return containerIn(stack, name), nil
}

// containerIn is stack's container name for a runner, which checks by the slug that it is the stack's.
func containerIn(stack *Stack, name string) shelljob.Container {
	return shelljob.Container{
		StackID: stack.ID, StackName: stack.Name, StackSlug: stack.Slug, Machine: stack.Machine, Name: name, Mask: terminalMask(stack.Env),
	}
}

// terminalMask hides the stack's env values as its logs do. A value of several lines is hidden as a terminal prints it, and
// line by line, since a command's output comes in lines and what is kept can start in the middle of one.
func terminalMask(env map[string]string) shelljob.Mask {
	printed := make(map[string]string, len(env))
	for name, value := range env {
		printed[name] = value
		if strings.Contains(value, "\n") {
			lines := strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
			printed[name+"\n"] = strings.Join(lines, "\r\n")
			for i, line := range lines {
				printed[fmt.Sprintf("%s\n%d", name, i)] = strings.TrimSpace(line)
			}
		}
	}
	return containerMask{containerlog.EnvMask(printed)}
}

// containerMask also hides the stack's own token, which is no variable the stack knows the value of.
type containerMask struct{ env *strings.Replacer }

func (m containerMask) Replace(text string) string { return hideCredential(m.env.Replace(text)) }

func (h *Handler) openTerminal(w http.ResponseWriter, r *http.Request) {
	var req shelljob.TerminalSize
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	job, err := h.svc.OpenTerminal(r.Context(), r.PathValue("id"), r.PathValue("name"), req)
	httpx.Reply(w, http.StatusCreated, job, err)
}
