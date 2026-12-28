package main

import (
	"context"
	"errors"
	"slices"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ deploy.CampaignAccess = campaignAccess{}

// campaignAccess adapts plays and access to deploy's CampaignAccess seam (ADR 0017); who may open a stack is asked as
// for a runbook's doc.
type campaignAccess struct {
	runbookAccess
	plays *storage.PlaysRepo
	who   *access.Service
}

// TicketPlay names a play switched on for the project's tickets, and to a person only one they can see.
func (c campaignAccess) TicketPlay(ctx context.Context, projectID, playID string) (string, bool, error) {
	project, err := c.projects.Get(ctx, projectID)
	if err != nil {
		return "", false, err
	}
	p, err := c.plays.Get(ctx, playID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if p.WorkspaceID != project.WorkspaceID || !p.Enabled || p.Type != plays.TypeTicket || slices.Contains(p.ExcludedProjectIDs, projectID) {
		return "", false, nil
	}
	if user := identity.ActorID(ctx); user != "" && !c.who.PlaysWith(ctx, user, p.WorkspaceID, permissions.PlaysRead, []string{p.ID})[p.ID] {
		return "", false, nil
	}
	return p.Label, true, nil
}
