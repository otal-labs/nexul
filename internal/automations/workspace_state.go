package automations

import (
	"context"
	"encoding/json"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// workspaceEvent is the part of workspace.archived and workspace.restored automations reads, declared consumer-side.
type workspaceEvent struct {
	WorkspaceID string `json:"workspace_id"`
}

// accountEvent is the part of the account.* events automations reads, declared consumer-side.
type accountEvent struct {
	AccountID string `json:"account_id"`
}

// HandleAccountClosed drops the live connections of the automations a disabled or removed account made, which were
// handed events and secrets before. None is let in while the account is closed, so its return has nothing to drop.
func (s *Service) HandleAccountClosed(ctx context.Context, ev eventbus.Event) error {
	return s.eachMadeBy(ctx, ev, func(a *Automation) { s.conns.Disconnect(a.ID, "creator's account closed") })
}

// HandleWorkspaceArchived drops live connections, which were handed events and secrets before the archive.
func (s *Service) HandleWorkspaceArchived(ctx context.Context, ev eventbus.Event) error {
	return s.eachInWorkspace(ctx, ev, func(a *Automation) { s.conns.Disconnect(a.ID, "workspace archived") })
}

// HandleWorkspaceRestored drops the idle connections of a workspace that was archived, so they reconnect with secrets.
func (s *Service) HandleWorkspaceRestored(ctx context.Context, ev eventbus.Event) error {
	return s.eachInWorkspace(ctx, ev, func(a *Automation) { s.conns.Disconnect(a.ID, "workspace restored") })
}

func (s *Service) eachMadeBy(ctx context.Context, ev eventbus.Event, do func(*Automation)) error {
	var e accountEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	return s.each(ctx, func(a *Automation) bool { return e.AccountID != "" && a.CreatedBy == e.AccountID }, do)
}

func (s *Service) eachInWorkspace(ctx context.Context, ev eventbus.Event, do func(*Automation)) error {
	var e workspaceEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	return s.each(ctx, func(a *Automation) bool { return a.WorkspaceID == e.WorkspaceID }, do)
}

func (s *Service) each(ctx context.Context, picks func(*Automation) bool, do func(*Automation)) error {
	if s.conns == nil {
		return nil
	}
	all, err := s.repo.List(ctx)
	if err != nil {
		return apperrs.Retryable(fmt.Errorf("list automations: %w", err))
	}
	for i := range all {
		if picks(&all[i]) {
			do(&all[i])
		}
	}
	return nil
}
