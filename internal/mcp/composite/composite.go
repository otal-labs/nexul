// Package composite holds the MCP tools that compose more than one domain; it imports only the domains it composes.
package composite

import (
	"context"
	"errors"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// step is one use-case call of an update; hint says where the valid values for its field come from.
type step struct {
	field string
	hint  string
	run   func(ctx context.Context) error
}

// part is one of the changes a step makes when it was sent.
type part struct {
	name string
	sent bool
	run  func(ctx context.Context) error
}

// partlyError is a step that failed after some of its own parts were saved.
type partlyError struct {
	saved []string
	err   error
}

func (e *partlyError) Error() string { return e.err.Error() }

func (e *partlyError) Unwrap() error { return e.err }

// runParts makes the sent parts of one step in order and stops at the first failure, naming what it had saved.
func runParts(ctx context.Context, parts ...part) error {
	var saved []string
	for _, p := range parts {
		if !p.sent {
			continue
		}
		if err := p.run(ctx); err != nil {
			return &partlyError{saved: saved, err: fmt.Errorf("%s: %w", p.name, err)}
		}
		saved = append(saved, p.name)
	}
	return nil
}

// runSteps applies steps in order and stops at the first failure, since each use-case commits on its own.
func runSteps(ctx context.Context, steps []step) ([]string, error) {
	applied := []string{}
	for _, s := range steps {
		err := s.run(ctx)
		if err == nil {
			applied = append(applied, s.field)
			continue
		}
		if partly := (*partlyError)(nil); errors.As(err, &partly) {
			for _, name := range partly.saved {
				applied = append(applied, s.field+"."+name)
			}
		}
		if s.hint != "" {
			err = fmt.Errorf("%w (%s)", err, s.hint)
		}
		if len(applied) == 0 {
			return applied, fmt.Errorf("%s: %w; nothing was changed", s.field, err)
		}
		return applied, &mcptool.PartialError{Applied: applied, Err: fmt.Errorf("%s: %w; nothing after %s was tried", s.field, err, s.field)}
	}
	return applied, nil
}

// requireOwnerActor refuses a call with no signed-in caller; an empty id would read as a trusted adapter and skip the gate.
func requireOwnerActor(ctx context.Context) error {
	a, ok := identity.ActorFromCtx(ctx)
	if !ok || a.ID == "" {
		return fmt.Errorf("%w: changing a project needs a signed-in owner", apperrs.ErrUnauthorized)
	}
	return nil
}

// moveTo returns ids with id moved to position, clamped to the list, for the use-cases that take a whole new order.
func moveTo(ids []string, id string, position int) []string {
	rest := slices.DeleteFunc(slices.Clone(ids), func(x string) bool { return x == id })
	return slices.Insert(rest, min(max(position, 0), len(rest)), id)
}
