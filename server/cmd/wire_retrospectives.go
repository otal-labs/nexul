package main

import (
	"context"
	"errors"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var _ deploy.RetrospectiveDocs = retroDocs{}

// retroDocs adapts docs and access to deploy's retrospective seam (ADR 0017), over the same reader check a release's
// listed draft uses.
type retroDocs struct {
	releaseDocs
}

// Create writes the doc as the caller, so docs:write in the folder and docs:publish for a published one are asked.
func (d retroDocs) Create(ctx context.Context, projectID, folderID, title, markdown string) (string, error) {
	doc, err := d.docs.CreateInFolder(ctx, projectID, folderID, title, markdown)
	if err != nil {
		return "", err
	}
	return doc.ID, nil
}

func (d retroDocs) Write(ctx context.Context, docID, title, markdown string) error {
	return d.WriteNotes(ctx, docID, title, markdown)
}

func (d retroDocs) Published(ctx context.Context, projectID, folderID string) (bool, error) {
	return d.docs.FolderPublished(ctx, projectID, folderID)
}

func (d retroDocs) Trash(ctx context.Context, docID string) error { return d.docs.Delete(ctx, docID) }

// State reads the doc whoever asks: an archived doc is live, one in the trash is not, since its person deleted it.
func (d retroDocs) State(ctx context.Context, docID string) (bool, bool, error) {
	doc, err := d.stored.GetByID(ctx, docID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, false, nil
	}
	if err != nil || doc.DeletedAt != nil {
		return false, false, err
	}
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return true, false, nil
	}
	return true, d.access.CanDocs(ctx, actor.ID, doc.ProjectID, []string{docID}, permissions.DocsRead)[docID], nil
}

func (d retroDocs) OpenToReaders(ctx context.Context, docID, projectID string, needs []deploy.ReaderNeed) (map[deploy.ReaderNeed]bool, error) {
	return docReadersHold(ctx, d.access, d.projects, d.members, docID, projectID, needs)
}

var _ docs.Retrospectives = docRetrospectives{}

// docRetrospectives adapts deploy's retrospective use-case to doc_create's episode_id (ADR 0017).
type docRetrospectives struct {
	deploy *deploy.Service
}

func (d docRetrospectives) WriteRetrospective(ctx context.Context, episodeID, folderID string) (string, string, error) {
	r, err := d.deploy.WriteRetrospective(ctx, "", episodeID, folderID)
	if err != nil {
		return "", "", err
	}
	if r.Existing {
		return r.DocID, "This episode's retrospective was written before; this is it.", nil
	}
	return r.DocID, r.Message, nil
}
