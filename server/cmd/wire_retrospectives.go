package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
)

var _ deploy.RetrospectiveDocs = retroDocs{}

// retroDocs adapts docs and access to deploy's retrospective seam (ADR 0017), over the same reader check a release's
// listed draft uses.
type retroDocs struct {
	releaseDocs
}

// Create writes the doc as the caller, so docs:write in the folder and docs:publish for a published one are asked.
func (d retroDocs) Create(ctx context.Context, projectID, folderID, title, markdown string) (string, error) {
	doc, err := d.docs.CreateInFolder(ctx, projectID, folderID, limits.CutName(title), markdown)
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

func (d retroDocs) Trash(ctx context.Context, docID string) error { return d.TrashNotes(ctx, docID) }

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
	can, err := d.access.CanDocs(ctx, actor.ID, doc.ProjectID, []string{docID}, permissions.DocsRead)
	return true, can[docID], err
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

var _ plays.Retrospectives = playsRetrospectives{}

// playsRetrospectives reads a retrospective for the play that drafts its narrative, and refuses a doc the run could not
// save to before it spends a turn.
type playsRetrospectives struct {
	deploy *deploy.Service
	docs   *docs.Service
	access runbookChecks
}

func (p playsRetrospectives) Retrospective(ctx context.Context, docID string) (plays.RetrospectiveDoc, error) {
	doc, err := p.docs.Get(ctx, docID)
	if err != nil {
		return plays.RetrospectiveDoc{}, err
	}
	is, err := p.deploy.IsRetrospective(ctx, docID)
	if err != nil {
		return plays.RetrospectiveDoc{}, err
	}
	if !is {
		return plays.RetrospectiveDoc{}, fmt.Errorf("%w: doc %s is no episode's retrospective", apperrs.ErrNotFound, docID)
	}
	if doc.Locked {
		return plays.RetrospectiveDoc{}, fmt.Errorf("%w: the retrospective is locked; unlock it to draft in it", apperrs.ErrConflict)
	}
	actor, _ := identity.ActorFromCtx(ctx)
	can, err := p.access.CanDocs(ctx, actor.ID, doc.ProjectID, []string{docID}, permissions.DocsWrite)
	if err != nil {
		return plays.RetrospectiveDoc{}, err
	}
	if !can[docID] {
		return plays.RetrospectiveDoc{}, fmt.Errorf("%w: drafting a retrospective needs docs:write on it", apperrs.ErrForbidden)
	}
	public, err := p.docs.IsPublic(ctx, docID)
	if err != nil {
		return plays.RetrospectiveDoc{}, err
	}
	if public {
		return plays.RetrospectiveDoc{}, fmt.Errorf("%w: anyone can open the retrospective, through a public site or a share link, and a draft is never "+
			"written straight onto the internet; move it out of the published folder and revoke its share links, then draft", apperrs.ErrConflict)
	}
	text, err := richtext.ToMarkdown(doc.Body)
	if err != nil {
		return plays.RetrospectiveDoc{}, fmt.Errorf("render doc %s: %w", docID, err)
	}
	return plays.RetrospectiveDoc{ProjectID: doc.ProjectID, Text: text}, nil
}
