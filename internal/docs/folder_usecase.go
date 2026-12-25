package docs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ListFolders returns a project's folders, the default first; a viewer without docs:write sees only the folders
// holding a doc they can open, which folder rules decide with the doc's own, and the folders those sit inside.
func (s *Service) ListFolders(ctx context.Context, projectID string) ([]*Folder, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if err := s.requireProject(ctx, projectID, permissions.Member); err != nil {
		return nil, err
	}
	folders, err := s.repo.ListFolders(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list folders for project %s: %w", projectID, err)
	}
	pubs, err := s.listPublications(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("publications of project %s: %w", projectID, err)
	}
	s.withPublications(ctx, folders, pubs)
	return s.seenFolders(ctx, projectID, folders, func() ([]*Doc, error) { return s.repo.ListByProject(ctx, projectID) })
}

// SeesFolder prepares the check ListFolders makes for one of projectID's folders, for a frame sent to many people: the
// folders and docs are read once, and the returned check asks only what the person on its ctx may see.
func (s *Service) SeesFolder(ctx context.Context, projectID, folderID string) (func(context.Context) error, error) {
	folders, err := s.repo.ListFolders(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list folders for project %s: %w", projectID, err)
	}
	inProject := sync.OnceValues(func() ([]*Doc, error) { return s.repo.ListByProject(ctx, projectID) })
	return func(ctx context.Context) error {
		if err := s.requireProject(ctx, projectID, permissions.Member); err != nil {
			return err
		}
		seen, err := s.seenFolders(ctx, projectID, slices.Clone(folders), inProject)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(seen, func(f *Folder) bool { return f.ID == folderID }) {
			return fmt.Errorf("%w: folder %s", apperrs.ErrNotFound, folderID)
		}
		return nil
	}, nil
}

// seenFolders keeps the folders of projectID the caller sees; inProject reads the project's docs when that takes them.
func (s *Service) seenFolders(ctx context.Context, projectID string, folders []*Folder, inProject func() ([]*Doc, error)) ([]*Folder, error) {
	denied, err := s.readDeniedFolders(ctx, projectID)
	if err != nil {
		return nil, err
	}
	writes := s.requireProject(ctx, projectID, permissions.DocsWrite) == nil
	if writes && len(denied) == 0 {
		return folders, nil
	}
	ds, err := inProject()
	if err != nil {
		return nil, fmt.Errorf("list docs for project %s: %w", projectID, err)
	}
	holding, err := s.foldersHolding(ctx, ds, folders)
	if err != nil {
		return nil, err
	}
	// A writer sees every folder but one whose docs:read a rule denies them, which shows only around a doc they can open.
	return slices.DeleteFunc(folders, func(f *Folder) bool { return !holding[f.ID] && (!writes || slices.Contains(denied, f.ID)) }), nil
}

// ListFolderViews is ListFolders with what the caller may do with each folder, from one read of the rules per action:
// changing it also takes docs:write in the project, as writableFolder asks (ADR 0205).
func (s *Service) ListFolderViews(ctx context.Context, projectID string) ([]FolderView, error) {
	folders, err := s.ListFolders(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]FolderView, 0, len(folders))
	for _, f := range folders {
		out = append(out, FolderView{Folder: f})
	}
	for _, action := range []permissions.Action{permissions.DocsWrite, permissions.DocsPublish} {
		if action == permissions.DocsWrite && s.requireProject(ctx, projectID, action) != nil {
			continue
		}
		answer, err := s.folderDocs(ctx, projectID, action)
		if err != nil {
			return nil, err
		}
		for i, f := range folders {
			if answer(f.ID) == nil {
				out[i].Actions = out[i].Actions.With(action)
			}
		}
	}
	return out, nil
}

// foldersHolding is the folders holding one of ds the caller can open, and every folder those sit inside.
func (s *Service) foldersHolding(ctx context.Context, ds []*Doc, folders []*Folder) (map[string]bool, error) {
	reads, err := s.canEach(ctx, ds, permissions.DocsRead)
	if err != nil {
		return nil, err
	}
	parents := make(map[string]string, len(folders))
	for _, f := range folders {
		parents[f.ID] = f.ParentID
	}
	holding := map[string]bool{}
	for _, d := range ds {
		for id := d.FolderID; reads[d.ID] && id != "" && !holding[id]; id = parents[id] {
			holding[id] = true
		}
	}
	return holding, nil
}

// readDeniedFolders is the folders of projectID whose docs:read a rule denies the caller.
func (s *Service) readDeniedFolders(ctx context.Context, projectID string) ([]string, error) {
	if s.access == nil {
		return nil, nil
	}
	reach, err := s.access.DocsWith(ctx, actorID(ctx), projectID, permissions.DocsRead)
	if err != nil {
		return nil, fmt.Errorf("folder rules of project %s: %w", projectID, err)
	}
	return reach.DeniedFolders, nil
}

// CreateFolder adds a folder to a project (docs:write), inside parentID or at the top when it is empty; a name another
// folder of that parent has, ignoring case, conflicts.
func (s *Service) CreateFolder(ctx context.Context, projectID, parentID, name string) (*Folder, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	name, err := folderName(name)
	if err != nil {
		return nil, err
	}
	if err := s.requireProject(ctx, projectID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	parentID, err = s.writableParent(ctx, projectID, parentID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	f := &Folder{ID: ids.New(), ProjectID: projectID, ParentID: parentID, Name: name, CreatedAt: now, UpdatedAt: now}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFolderCreated, Payload: FolderEvent{Folder: *f, ActorID: actorID(ctx)}}
	if err := s.repo.CreateFolder(ctx, f, evt); err != nil {
		return nil, folderWriteErr(name, err)
	}
	return f, nil
}

// RenameFolder renames a folder (docs:write), the default one included.
func (s *Service) RenameFolder(ctx context.Context, id, name string) (*Folder, error) {
	name, err := folderName(name)
	if err != nil {
		return nil, err
	}
	defer s.changingFolders.Take(id)()
	f, err := s.writableFolder(ctx, id)
	if err != nil {
		return nil, err
	}
	renamed := *f
	renamed.Name = name
	return s.updateFolder(ctx, f, &renamed)
}

var errFolderReviewOnOwnDevice = fmt.Errorf("%w: turn a folder's review on or off in the web app, signed in as yourself", apperrs.ErrForbidden)

// SetFolderReview turns a folder's review on or off (docs:write in its project): with it on, an agent's edit to one of
// the folder's own docs becomes a change request. Only a person in the web app changes it, or a run could switch it off.
func (s *Service) SetFolderReview(own identity.OwnDevice, id string, on bool) (*Folder, error) {
	ctx := own.Context()
	defer s.changingFolders.Take(id)()
	f, err := s.writableFolder(ctx, id)
	if err != nil {
		return nil, err
	}
	if f.ReviewRequired == on {
		return f, nil
	}
	changed := *f
	changed.ReviewRequired = on
	return s.updateFolder(ctx, f, &changed)
}

// MoveFolder puts a folder inside parentID, or at the top when it is empty (docs:write), with every folder and doc in
// it; the default folder stays at the top, and no folder goes inside itself.
func (s *Service) MoveFolder(ctx context.Context, id, parentID string) (*Folder, error) {
	defer s.changingFolders.Take(id)()
	f, err := s.writableFolder(ctx, id)
	if err != nil {
		return nil, err
	}
	parentID, err = s.writableParent(ctx, f.ProjectID, parentID)
	if err != nil {
		return nil, err
	}
	if f.ParentID == parentID {
		return f, nil
	}
	if f.IsDefault {
		return nil, fmt.Errorf("%w: %s is the project's default folder, which stays at the top level", apperrs.ErrInvalid, f.Name)
	}
	moved := *f
	moved.ParentID = parentID
	return s.updateFolder(ctx, f, &moved)
}

func (s *Service) updateFolder(ctx context.Context, from, to *Folder) (*Folder, error) {
	to.UpdatedAt = s.now().UTC()
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFolderUpdated, Payload: FolderUpdatedEvent{
		Folder: *to, PreviousName: from.Name, PreviousParentID: from.ParentID, ActorID: actorID(ctx),
	}}
	if err := s.repo.UpdateFolder(ctx, to, evt); err != nil {
		return nil, folderWriteErr(to.Name, err)
	}
	return to, nil
}

// DeleteFolder deletes a folder and every folder inside it (docs:write) and moves all their docs to its parent, or to
// the project's default folder, which is never deleted, when it is top-level or its parent is published: a delete never
// makes a doc public.
func (s *Service) DeleteFolder(ctx context.Context, id string) error {
	f, err := s.writableFolder(ctx, id)
	if err != nil {
		return err
	}
	if f.IsDefault {
		return fmt.Errorf("%w: %s is the project's default folder, which can be renamed but not deleted", apperrs.ErrInvalid, f.Name)
	}
	to, err := s.folderIn(ctx, f.ProjectID, f.ParentID)
	if err != nil {
		return err
	}
	pubs, err := s.listPublications(ctx, f.ProjectID)
	if err != nil {
		return fmt.Errorf("publications of project %s: %w", f.ProjectID, err)
	}
	if _, public := pubs[to]; public {
		if to, err = s.folderIn(ctx, f.ProjectID, ""); err != nil {
			return err
		}
	}
	// Its docs land in to, which is a move of each of them.
	gone, err := s.repo.FolderSubtree(ctx, f.ID)
	if err != nil {
		return fmt.Errorf("folders inside %s: %w", f.ID, err)
	}
	if err := s.requireMoveReviewed(ctx, to, gone...); err != nil {
		return err
	}
	evts, err := s.folderDeletedEvents(ctx, f, to)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteFolder(ctx, f.ID, to, evts...); err != nil {
		return fmt.Errorf("delete folder %s: %w", id, err)
	}
	return nil
}

// folderDeletedEvents is one doc.folder.deleted per folder of f's subtree, f first.
func (s *Service) folderDeletedEvents(ctx context.Context, f *Folder, to string) ([]eventbus.OutboxEvent, error) {
	subtree, err := s.repo.FolderSubtree(ctx, f.ID)
	if err != nil {
		return nil, fmt.Errorf("folders inside %s: %w", f.ID, err)
	}
	folders, err := s.repo.ListFolders(ctx, f.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("list folders for project %s: %w", f.ProjectID, err)
	}
	evts := []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicFolderDeleted, Payload: FolderDeletedEvent{Folder: *f, MovedToFolderID: to, ActorID: actorID(ctx)}}}
	for _, inner := range folders {
		if inner.ID == f.ID || !slices.Contains(subtree, inner.ID) {
			continue
		}
		evts = append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFolderDeleted, Payload: FolderDeletedEvent{Folder: *inner, MovedToFolderID: to, ActorID: actorID(ctx)}})
	}
	return evts, nil
}

// MoveToFolder moves a doc into another folder of its project, needing docs:write on the doc; a locked doc moves too.
func (s *Service) MoveToFolder(ctx context.Context, docID, folderID string) (*Doc, error) {
	if strings.TrimSpace(docID) == "" || strings.TrimSpace(folderID) == "" {
		return nil, fmt.Errorf("%w: doc id and folder id are required", apperrs.ErrInvalid)
	}
	d, err := s.repo.GetByID(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("move doc %s: %w", docID, err)
	}
	if err := s.require(ctx, d.ID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	to, err := s.folderIn(ctx, d.ProjectID, folderID)
	if err != nil {
		return nil, err
	}
	if d.FolderID == to {
		return d, nil
	}
	if err := s.requireFolderDocs(ctx, d.ProjectID, to, permissions.DocsWrite); err != nil {
		return nil, err
	}
	if err := s.requireMoveReviewed(ctx, to, d.FolderID); err != nil {
		return nil, err
	}
	if err := s.requireIntoPublic(ctx, d.ProjectID, to); err != nil {
		return nil, err
	}
	moved := *d
	moved.FolderID = to
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMoved, Payload: MovedEvent{Doc: moved, FromFolderID: d.FolderID, ActorID: actorID(ctx)}}
	if err := s.repo.SetDocFolder(ctx, d.ID, to, evt); err != nil {
		return nil, fmt.Errorf("move doc %s: %w", docID, err)
	}
	return &moved, nil
}

// folderIn resolves where a doc in projectID goes: folderID when it is one of the project's, its default when empty.
func (s *Service) folderIn(ctx context.Context, projectID, folderID string) (string, error) {
	folderID = strings.TrimSpace(folderID)
	if folderID == "" {
		main, err := s.repo.DefaultFolder(ctx, projectID)
		if err != nil {
			return "", fmt.Errorf("default folder of project %s: %w", projectID, err)
		}
		return main.ID, nil
	}
	f, err := s.repo.GetFolder(ctx, folderID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && f.ProjectID != projectID) {
		return "", fmt.Errorf("%w: folder %s is not a folder of this project", apperrs.ErrInvalid, folderID)
	}
	if err != nil {
		return "", fmt.Errorf("get folder %s: %w", folderID, err)
	}
	return f.ID, nil
}

// parentIn resolves where a new or moved folder of projectID sits: inside parentID when it is one of the project's
// folders, at the top when it is empty.
func (s *Service) parentIn(ctx context.Context, projectID, parentID string) (string, error) {
	if strings.TrimSpace(parentID) == "" {
		return "", nil
	}
	return s.folderIn(ctx, projectID, parentID)
}

// writableParent is parentIn for a caller who holds docs:write on that folder through its rules.
func (s *Service) writableParent(ctx context.Context, projectID, parentID string) (string, error) {
	parentID, err := s.parentIn(ctx, projectID, parentID)
	if err != nil || parentID == "" {
		return parentID, err
	}
	return parentID, s.requireFolderDocs(ctx, projectID, parentID, permissions.DocsWrite)
}

// writableFolder is the folder id for a caller who holds docs:write on it through its rules, not only in its project.
func (s *Service) writableFolder(ctx context.Context, id string) (*Folder, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: folder id is required", apperrs.ErrInvalid)
	}
	f, err := s.repo.GetFolder(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get folder %s: %w", id, err)
	}
	if err := s.requireProject(ctx, f.ProjectID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	if err := s.requireFolderDocs(ctx, f.ProjectID, f.ID, permissions.DocsWrite); err != nil {
		return nil, err
	}
	return f, nil
}

func folderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: folder name is required", apperrs.ErrInvalid)
	}
	return name, limits.Name("a folder's name", name, "")
}

func folderWriteErr(name string, err error) error {
	if errors.Is(err, apperrs.ErrConflict) {
		return fmt.Errorf("%w: a folder named %s is already there", apperrs.ErrConflict, name)
	}
	if errors.Is(err, apperrs.ErrInvalid) {
		return err
	}
	return fmt.Errorf("save folder %s: %w", name, err)
}
