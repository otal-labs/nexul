package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ tickets.NotesDocs = releaseDocs{}

// releaseDocs adapts docs and access to the tickets domain's release doc seam (ADR 0017).
type releaseDocs struct {
	docs   *docs.Service
	stored interface {
		GetByID(ctx context.Context, id string) (*docs.Doc, error)
	}
	access   runbookChecks
	projects *storage.ProjectsRepo
	members  interface {
		ListMemberUserIDs(ctx context.Context, workspaceID string) ([]string, error)
	}
}

// CreateNotes writes a release's listed draft as a doc in the project's default folder, as the caller.
func (d releaseDocs) CreateNotes(ctx context.Context, projectID, title, markdown string) (string, error) {
	doc, err := d.docs.Create(ctx, projectID, title, markdown)
	if err != nil {
		return "", err
	}
	return doc.ID, nil
}

// WriteNotes replaces the listed draft's body as a new version, as the caller who created it.
func (d releaseDocs) WriteNotes(ctx context.Context, docID, title, markdown string) error {
	_, err := d.docs.Update(ctx, docID, title, markdown)
	return err
}

// Exists reads the doc whoever asks, so a drafter who cannot read docs never drafts a second copy; archived counts, and
// a doc in the trash does not, since its person deleted it.
func (d releaseDocs) Exists(ctx context.Context, docID string) (bool, error) {
	doc, err := d.stored.GetByID(ctx, docID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return doc.DeletedAt == nil, nil
}

// OpenToReaders asks every member of projectID's workspace who may read docID whether they may open each ticket project,
// so it fails closed; a workspace past maxTicketReaderChecks opens nothing, as runbooks do (ADR 0230).
func (d releaseDocs) OpenToReaders(ctx context.Context, docID, projectID string, ticketProjectIDs []string) (map[string]bool, error) {
	ctx = access.WithMemo(ctx, d.access.NewMemo())
	project, err := d.projects.Get(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("get project %s: %w", projectID, err)
	}
	userIDs, err := d.members.ListMemberUserIDs(ctx, project.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members of workspace %s: %w", project.WorkspaceID, err)
	}
	open := make(map[string]bool, len(ticketProjectIDs))
	if len(userIDs) > maxTicketReaderChecks {
		return open, nil
	}
	for _, id := range ticketProjectIDs {
		open[id] = true
	}
	for _, userID := range userIDs {
		if !d.access.CanDocs(ctx, userID, projectID, []string{docID}, permissions.DocsRead)[docID] {
			continue
		}
		for id := range open {
			if !open[id] {
				continue
			}
			if open[id], err = d.access.InProject(ctx, userID, id, permissions.TicketsRead); err != nil {
				return nil, fmt.Errorf("check who reads the tickets of project %s: %w", id, err)
			}
		}
	}
	return open, nil
}
