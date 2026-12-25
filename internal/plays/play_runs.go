package plays

import (
	"context"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ticketRuns is the runs on tickets the caller may see: on tickets they read, and their own on any; nil for all of them.
func ticketRuns(ctx context.Context, perm PermissionGate) (*TicketRuns, error) {
	projectIDs, all, err := perm.CallerProjects(ctx, permissions.TicketsRead)
	if err != nil {
		return nil, fmt.Errorf("list the projects whose tickets the caller reads: %w", err)
	}
	if all {
		return nil, nil //nolint:nilnil // nil is every ticket's runs, as in RunScope
	}
	return &TicketRuns{ProjectIDs: projectIDs, Mine: actorID(ctx)}, nil
}

// runScope is the runs the caller may see on a play they see: those in projects they open, a doc's run only where they
// may see the doc's thread, as requireThread asks of a doc's own trail list, and a ticket's as ticketRuns says.
func runScope(ctx context.Context, perm PermissionGate) (RunScope, error) {
	projectIDs, all, err := perm.CallerProjects(ctx, permissions.Member)
	if err != nil {
		return RunScope{}, fmt.Errorf("list the projects the caller may open: %w", err)
	}
	scope := RunScope{ProjectScope: ProjectScope{All: all, ProjectIDs: projectIDs}}
	if all {
		return scope, nil
	}
	docs, err := perm.DocsWith(ctx, actorID(ctx), "", permissions.DocsThread)
	if err != nil {
		return RunScope{}, fmt.Errorf("list the docs whose thread the caller may see: %w", err)
	}
	scope.Docs = &docs
	scope.Tickets, err = ticketRuns(ctx, perm)
	return scope, err
}

// ListPlayRuns pages a play's runs across every target the caller may see, newest first, or with waiting the runs
// waiting on an answer, oldest first; a play they can't see is not found.
func (r *Runner) ListPlayRuns(ctx context.Context, playID string, waiting bool, w paging.Window) ([]PlayRun, int, error) {
	playID = strings.TrimSpace(playID)
	if playID == "" {
		return nil, 0, fmt.Errorf("%w: play id is required", apperrs.ErrInvalid)
	}
	play, err := r.plays.Get(ctx, playID)
	if err != nil {
		return nil, 0, fmt.Errorf("get play %s: %w", playID, err)
	}
	if err := allowed(ctx, r.perm, actorID(ctx), play.WorkspaceID, permissions.PlaysRead, resourceTypePlay, play.ID, fmt.Errorf("get play %s: %w", playID, apperrs.ErrNotFound)); err != nil {
		return nil, 0, err
	}
	scope, err := runScope(ctx, r.perm)
	if err != nil {
		return nil, 0, err
	}
	runs, total, err := r.trails.ListPlayRuns(ctx, play.ID, scope, waiting, w.Clamped())
	if err != nil {
		return nil, 0, err
	}
	for i := range runs {
		if !isPerson(ctx, runs[i].StarterID) {
			runs[i].PassedOver = nil
		}
	}
	return runs, total, nil
}

// RunStats says how the runs of a play the caller sees went over a week and a month, counting only runs they may open.
func (s *Service) RunStats(ctx context.Context, workspaceID, playID string) (RunStats, error) {
	play, err := s.seen(ctx, workspaceID, playID)
	if err != nil {
		return RunStats{}, err
	}
	scope, err := runScope(ctx, s.perm)
	if err != nil {
		return RunStats{}, err
	}
	stats, err := s.repo.RunStats(ctx, play.ID, scope, s.now())
	if err != nil {
		return RunStats{}, fmt.Errorf("read the run stats of play %s: %w", play.ID, err)
	}
	return stats, nil
}

// withHealth fills each listed play's RunHealth from the runs the caller may see, in one read for the whole list.
func (s *Service) withHealth(ctx context.Context, list []Listed) error {
	if len(list) == 0 {
		return nil
	}
	scope, err := runScope(ctx, s.perm)
	if err != nil {
		return err
	}
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	health, err := s.repo.RunHealth(ctx, ids, scope, s.now().Add(-healthWindow))
	if err != nil {
		return fmt.Errorf("read the health of the plays: %w", err)
	}
	for i := range list {
		list[i].RunHealth = health[list[i].ID]
	}
	return nil
}
