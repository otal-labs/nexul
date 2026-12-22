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

// HandleAccountClosed drops the live connections of the automations a disabled or removed account made.
func (s *Service) HandleAccountClosed(ctx context.Context, ev eventbus.Event) error {
	return s.eachMadeBy(ctx, ev, func(a *Automation) error { return s.pause(a, "creator's account closed") })
}

// HandleAccountReopened skips what was published while the creator's account was closed, as a restored workspace does.
func (s *Service) HandleAccountReopened(ctx context.Context, ev eventbus.Event) error {
	return s.eachMadeBy(ctx, ev, func(a *Automation) error { return s.resume(ctx, a, "creator's account active again") })
}

// HandleWorkspaceArchived drops live connections, which were handed events and secrets before the archive.
func (s *Service) HandleWorkspaceArchived(ctx context.Context, ev eventbus.Event) error {
	return s.eachInWorkspace(ctx, ev, func(a *Automation) error { return s.pause(a, "workspace archived") })
}

// HandleWorkspaceRestored skips what was published while archived, as switching an automation on does.
func (s *Service) HandleWorkspaceRestored(ctx context.Context, ev eventbus.Event) error {
	return s.eachInWorkspace(ctx, ev, func(a *Automation) error { return s.resume(ctx, a, "workspace restored") })
}

func (s *Service) pause(a *Automation, reason string) error {
	s.conns.Disconnect(a.ID, reason)
	return nil
}

func (s *Service) resume(ctx context.Context, a *Automation, reason string) error {
	if err := s.conns.SkipBacklog(ctx, a.ID); err != nil {
		return apperrs.Retryable(fmt.Errorf("skip automation %s backlog: %w", a.ID, err))
	}
	s.conns.Disconnect(a.ID, reason)
	return nil
}

func (s *Service) eachMadeBy(ctx context.Context, ev eventbus.Event, do func(*Automation) error) error {
	var e accountEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	return s.each(ctx, func(a *Automation) bool { return e.AccountID != "" && a.CreatedBy == e.AccountID }, do)
}

func (s *Service) eachInWorkspace(ctx context.Context, ev eventbus.Event, do func(*Automation) error) error {
	var e workspaceEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	return s.each(ctx, func(a *Automation) bool { return a.WorkspaceID == e.WorkspaceID }, do)
}

func (s *Service) each(ctx context.Context, picks func(*Automation) bool, do func(*Automation) error) error {
	if s.conns == nil {
		return nil
	}
	all, err := s.repo.List(ctx)
	if err != nil {
		return apperrs.Retryable(fmt.Errorf("list automations: %w", err))
	}
	for i := range all {
		if !picks(&all[i]) {
			continue
		}
		if err := do(&all[i]); err != nil {
			return err
		}
	}
	return nil
}
