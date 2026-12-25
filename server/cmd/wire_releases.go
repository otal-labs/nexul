package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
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
	members  memberLister
}

// CreateNotes writes a release's listed draft as a doc in the project's default folder, as the caller.
func (d releaseDocs) CreateNotes(ctx context.Context, projectID, title, markdown string) (string, error) {
	doc, err := d.docs.Create(ctx, projectID, limits.CutName(title), markdown)
	if err != nil {
		return "", err
	}
	return doc.ID, nil
}

// WriteNotes replaces the listed draft's body as a new version, as the caller who created it.
func (d releaseDocs) WriteNotes(ctx context.Context, docID, title, markdown string) error {
	_, err := d.docs.Update(ctx, docID, limits.CutName(title), markdown)
	return err
}

func (d releaseDocs) TrashNotes(ctx context.Context, docID string) error {
	return d.docs.Delete(ctx, docID)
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

// OpenToReaders answers, for each ticket project, whether every reader of docID may open its tickets (docReadersHold).
func (d releaseDocs) OpenToReaders(ctx context.Context, docID, projectID string, ticketProjectIDs []string) (map[string]bool, error) {
	needs := make([]deploy.ReaderNeed, len(ticketProjectIDs))
	for i, id := range ticketProjectIDs {
		needs[i] = deploy.ReaderNeed{ProjectID: id, Action: permissions.TicketsRead}
	}
	held, err := docReadersHold(ctx, d.access, d.projects, d.members, docID, projectID, needs)
	if err != nil {
		return nil, err
	}
	open := make(map[string]bool, len(needs))
	for _, n := range needs {
		open[n.ProjectID] = held[n]
	}
	return open, nil
}

// memberLister lists a workspace's members.
type memberLister interface {
	ListMemberUserIDs(ctx context.Context, workspaceID string) ([]string, error)
}

// docReadersHold asks every member of projectID's workspace who may read docID whether they hold each need, so a doc
// written from records holds only what all its readers may open at the source. It fails closed: a need is held only
// when every reader holds it, and a workspace past maxTicketReaderChecks holds none, as runbooks do (ADR 0230).
func docReadersHold(ctx context.Context, checks runbookChecks, projects *storage.ProjectsRepo, members memberLister, docID, projectID string, needs []deploy.ReaderNeed) (map[deploy.ReaderNeed]bool, error) {
	ctx = access.WithMemo(ctx, checks.NewMemo())
	project, err := projects.Get(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("get project %s: %w", projectID, err)
	}
	userIDs, err := members.ListMemberUserIDs(ctx, project.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members of workspace %s: %w", project.WorkspaceID, err)
	}
	held := make(map[deploy.ReaderNeed]bool, len(needs))
	if len(userIDs) > maxTicketReaderChecks {
		return held, nil
	}
	for _, n := range needs {
		held[n] = true
	}
	for _, userID := range userIDs {
		can, err := checks.CanDocs(ctx, userID, projectID, []string{docID}, permissions.DocsRead)
		if err != nil {
			return nil, fmt.Errorf("check who reads doc %s: %w", docID, err)
		}
		if !can[docID] {
			continue
		}
		for n := range held {
			if !held[n] {
				continue
			}
			if held[n], err = holds(ctx, checks, userID, n); err != nil {
				return nil, err
			}
		}
	}
	return held, nil
}

// holds is one reader's answer to one need.
func holds(ctx context.Context, checks runbookChecks, userID string, n deploy.ReaderNeed) (bool, error) {
	if n.StackID != "" {
		return permissions.ToldOf(ctx, func(ctx context.Context) (bool, error) {
			return checks.CanStack(ctx, userID, n.StackID, n.Action), nil
		})
	}
	ok, err := checks.InProject(ctx, userID, n.ProjectID, n.Action)
	if err != nil {
		return false, fmt.Errorf("check who holds %s in project %s: %w", n.Action, n.ProjectID, err)
	}
	return ok, nil
}

// playsReleaseNotes reads a release for the play that drafts its notes, and refuses a public or locked doc before a run
// spends a turn on what it could not save.
type playsReleaseNotes struct {
	tickets *tickets.Service
	docs    *docs.Service
}

func (n playsReleaseNotes) NotesSource(ctx context.Context, docID string) (plays.NotesSource, error) {
	listing, projectIDs, err := n.tickets.NotesSource(ctx, docID)
	if err != nil {
		return plays.NotesSource{}, err
	}
	public, err := n.docs.IsPublic(ctx, docID)
	if err != nil {
		return plays.NotesSource{}, err
	}
	if public {
		return plays.NotesSource{}, fmt.Errorf("%w: anyone can open the release's doc, through a public site or a share link, and drafted notes are never "+
			"written straight onto the internet; move it out of the published folder and revoke its share links, then draft", apperrs.ErrConflict)
	}
	locked, err := n.docs.Locked(ctx, docID)
	if err != nil {
		return plays.NotesSource{}, err
	}
	if locked {
		return plays.NotesSource{}, fmt.Errorf("%w: the release's doc is locked; unlock it to draft its notes", apperrs.ErrConflict)
	}
	return plays.NotesSource{Listing: listing, ProjectIDs: projectIDs}, nil
}
