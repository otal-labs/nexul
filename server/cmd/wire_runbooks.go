package main

import (
	"context"
	"fmt"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

var _ deploy.RunbookAccess = runbookAccess{}

// maxTicketReaderChecks bounds the per-member checks a crash ticket's consumer makes; a bigger workspace names no
// runbooks in its tickets (ADR 0230).
const maxTicketReaderChecks = 200

// runbookChecks is the part of the access domain runbooks ask; *access.Service is it.
type runbookChecks interface {
	CanDocs(ctx context.Context, userID, projectID string, docIDs []string, action permissions.Action) map[string]bool
	InProject(ctx context.Context, userID, projectID string, action permissions.Action) (bool, error)
	CanStack(ctx context.Context, userID, stackID string, action permissions.Action) bool
	NewMemo() *access.Memo
}

// runbookAccess adapts the access domain to deploy's RunbookAccess seam (ADR 0017): docs:read, as the docs list asks it.
type runbookAccess struct {
	access   runbookChecks
	projects *storage.ProjectsRepo
	members  interface {
		ListMemberUserIDs(ctx context.Context, workspaceID string) ([]string, error)
	}
}

func (a runbookAccess) Readable(ctx context.Context, projectID string, docIDs []string) (map[string]bool, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return map[string]bool{}, nil
	}
	return permissions.ToldOf(ctx, func(ctx context.Context) (map[string]bool, error) {
		return a.access.CanDocs(ctx, actor.ID, projectID, docIDs, permissions.DocsRead), nil
	})
}

// OpenToTicketReaders fails closed: a member whose check fails, or a workspace too big to check, names no doc.
func (a runbookAccess) OpenToTicketReaders(ctx context.Context, projectID string, docIDs []string) (map[string]bool, error) {
	return a.openToTicketReaders(ctx, projectID, docIDs, func(ctx context.Context, userID string) map[string]bool {
		return a.access.CanDocs(ctx, userID, projectID, docIDs, permissions.DocsRead)
	})
}

// StacksOpenToTicketReaders is OpenToTicketReaders for stacks, failing closed the same way.
func (a runbookAccess) StacksOpenToTicketReaders(ctx context.Context, projectID string, stackIDs []string) (map[string]bool, error) {
	return a.openToTicketReaders(ctx, projectID, stackIDs, func(ctx context.Context, userID string) map[string]bool {
		can := make(map[string]bool, len(stackIDs))
		for _, id := range stackIDs {
			can[id] = a.access.CanStack(ctx, userID, id, permissions.StacksRead)
		}
		return can
	})
}

func (a runbookAccess) openToTicketReaders(ctx context.Context, projectID string, itemIDs []string, reachOf func(ctx context.Context, userID string) map[string]bool) (map[string]bool, error) {
	ctx = access.WithMemo(ctx, a.access.NewMemo())
	project, err := a.projects.Get(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("get project %s: %w", projectID, err)
	}
	userIDs, err := a.members.ListMemberUserIDs(ctx, project.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members of workspace %s: %w", project.WorkspaceID, err)
	}
	if len(userIDs) > maxTicketReaderChecks {
		return map[string]bool{}, nil
	}
	open := make(map[string]bool, len(itemIDs))
	for _, id := range itemIDs {
		open[id] = true
	}
	for _, userID := range userIDs {
		reads, err := a.access.InProject(ctx, userID, projectID, permissions.TicketsRead)
		if err != nil {
			return nil, fmt.Errorf("check who reads the tickets of project %s: %w", projectID, err)
		}
		if !reads {
			continue
		}
		can := reachOf(ctx, userID)
		for id := range open {
			open[id] = open[id] && can[id]
		}
	}
	return open, nil
}
