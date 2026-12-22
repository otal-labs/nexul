package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// HandleComputerGrantChanged interrupts the turns a person is running on someone else's computer as soon as its share
// no longer gives them Run agents (ADR 0210).
func (s *Service) HandleComputerGrantChanged(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		ComputerID  string   `json:"computer_id"`
		UserID      string   `json:"user_id"`
		Permissions []string `json:"permissions"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if p.UserID == "" || slices.Contains(p.Permissions, string(permissions.ComputersAgents)) {
		return nil
	}
	s.endTurns(ctx, "its computer's share ended", func(t *activeTurn) bool {
		return t.computerID == p.ComputerID && t.viaUserID == p.UserID && t.ownerID != p.UserID
	})
	return nil
}

// HandleAccountClosed interrupts the turns of a disabled or removed account, and anyone's on its computers.
func (s *Service) HandleAccountClosed(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		AccountID string `json:"account_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	s.endTurns(ctx, "its account was closed", func(t *activeTurn) bool {
		return p.AccountID != "" && (t.viaUserID == p.AccountID || t.ownerID == p.AccountID)
	})
	return nil
}

func (s *Service) endTurns(ctx context.Context, why string, match func(*activeTurn) bool) {
	for _, t := range s.giveUpTurns(match) {
		if err := t.client.Interrupt(ctx, t.target); err != nil {
			s.log.Warn("agent: interrupt a turn", "why", why, "computer_id", t.computerID, "error", err)
		}
	}
}

// giveUpTurns gives up the matching turns still opening, and returns the open ones for the caller to interrupt.
func (s *Service) giveUpTurns(match func(*activeTurn) bool) []*activeTurn {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*activeTurn
	for _, turns := range s.active {
		for _, t := range turns {
			if match(t) && !t.giveUp() {
				out = append(out, t)
			}
		}
	}
	return out
}
