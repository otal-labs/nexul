package access

import (
	"context"
	"fmt"
	"slices"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Can reports whether userID may perform action on docID; in a project they are not in, the doc's own rules allow
// nothing.
func (s *Service) Can(ctx context.Context, userID, docID string, action permissions.Action) (bool, error) {
	held, err := s.CanDocs(ctx, userID, "", []string{docID}, action)
	if err != nil {
		return false, fmt.Errorf("read the access of %s to doc %s: %w", userID, docID, err)
	}
	return held[docID], nil
}

// CanDocs answers Can for each of docIDs from one read of the rules reaching userID on them, with each project's layers
// read once; a list of docs would otherwise pay for them per row. projectID, when every doc is in it, saves reading
// where each doc lives; empty, that is read for all of them at once. A read that failed is an error, since a list or a
// file made from its no would drop what it stands for.
func (s *Service) CanDocs(ctx context.Context, userID, projectID string, docIDs []string, action permissions.Action) (map[string]bool, error) {
	return permissions.ToldOf(ctx, func(ctx context.Context) (map[string]bool, error) {
		return s.canDocs(ctx, userID, projectID, docIDs, action, false), nil
	})
}

// ReadBeforeTrash answers whether userID could read docID were it not in the trash: who a trashed doc's frame reaches.
func (s *Service) ReadBeforeTrash(ctx context.Context, userID, docID string) bool {
	return s.CanBeforeTrash(ctx, userID, docID, permissions.DocsRead)
}

// CanBeforeTrash answers Can as if docID were not in the trash, for a check made before taking it out.
func (s *Service) CanBeforeTrash(ctx context.Context, userID, docID string, action permissions.Action) bool {
	return s.canDocs(ctx, userID, "", []string{docID}, action, true)[docID]
}

func (s *Service) canDocs(ctx context.Context, userID, projectID string, docIDs []string, action permissions.Action, beforeTrash bool) map[string]bool {
	out := make(map[string]bool, len(docIDs))
	if userID == "" || len(docIDs) == 0 {
		return out
	}
	read := permissions.Sure(s.memoized(ctx), func(ctx context.Context) bool {
		s.decideDocs(ctx, out, userID, projectID, docIDs, action, beforeTrash)
		return true
	})
	for id := range out {
		out[id] = out[id] && read
	}
	return out
}

func (s *Service) decideDocs(ctx context.Context, out map[string]bool, userID, projectID string, docIDs []string, action permissions.Action, beforeTrash bool) {
	scopes := s.docScopesIn(ctx, projectID, docIDs)
	for workspaceID, projectIDs := range projectsByWorkspace(scopes) {
		//nolint:errcheck // Read up front so the docs' projects cost one read per workspace, not one each; a failure reads again per check.
		_, _ = s.layerRules(ctx, userID, workspaceID, s.roleIDsIn(ctx, userID, workspaceID), projectIDs)
	}
	var own map[string]*DocRules
	for _, id := range docIDs {
		scope := scopes[id]
		if scope.Trashed && action != permissions.DocsDelete && !beforeTrash {
			continue
		}
		out[id], _ = decideOn(resourceTypeDoc, s.layers(ctx, userID, scope.WorkspaceID, scope.ProjectID), action, func() []*Rules {
			if own == nil {
				own = s.docRules(ctx, docIDs, userID)
			}
			return own[id].chain()
		})
	}
}

// projectsByWorkspace is the projects scopes name, by workspace.
func projectsByWorkspace(scopes map[string]DocScope) map[string][]string {
	out := map[string][]string{}
	for _, scope := range scopes {
		if scope.WorkspaceID == "" || scope.ProjectID == "" || slices.Contains(out[scope.WorkspaceID], scope.ProjectID) {
			continue
		}
		out[scope.WorkspaceID] = append(out[scope.WorkspaceID], scope.ProjectID)
	}
	return out
}

// DocsWith is what a doc list filters by in SQL for action; a doc passes exactly when CanDocs would (ADR 0140, ADR 0148).
func (s *Service) DocsWith(ctx context.Context, userID, projectID string, action permissions.Action) (permissions.DocReach, error) {
	if withheld(ctx, userID, action) {
		return permissions.DocReach{ProjectIDs: []string{}, AllowedFolders: []string{}, DeniedFolders: []string{}, Allowed: []string{}, Denied: []string{}}, nil
	}
	ctx = s.memoized(ctx)
	workspaceIDs, projectIDs, err := s.ProjectsAnywhere(ctx, userID, action)
	if err != nil {
		return permissions.DocReach{}, err
	}
	ruled, err := s.ruledProjects(ctx, userID, workspaceIDs)
	if err != nil {
		return permissions.DocReach{}, err
	}
	if projectID != "" {
		ruled = slices.DeleteFunc(ruled, func(id string) bool { return id != projectID })
	}
	if len(ruled) == 0 {
		return permissions.DocReach{ProjectIDs: projectIDs, AllowedFolders: []string{}, DeniedFolders: []string{}, Allowed: []string{}, Denied: []string{}}, nil
	}
	given, err := s.projectAnswers(ctx, userID, workspaceIDs, projectIDs, action, permissions.DocsRead)
	if err != nil {
		return permissions.DocReach{}, err
	}
	reach, err := s.repo.DocRuleTurns(ctx, userID, action, ruled, given.acting, given.readDenied)
	if err != nil {
		return permissions.DocReach{}, fmt.Errorf("doc rules of %s: %w", userID, err)
	}
	reach.ProjectIDs = given.both
	return reach, nil
}

// projectAnswers is what projects say about an action before the rules nearer the thing: those that give it by itself,
// those where a rule denies the read it needs, and those that give both. A nearer rule may allow the read again, so a
// list needs the first two apart.
type projectAnswers struct{ acting, readDenied, both []string }

// projectAnswers splits held, the projects of workspaceIDs where userID holds action, by what each says about read.
func (s *Service) projectAnswers(ctx context.Context, userID string, workspaceIDs, held []string, action, read permissions.Action) (projectAnswers, error) {
	out := projectAnswers{acting: held, readDenied: []string{}, both: held}
	if action == read {
		return out, nil
	}
	for _, workspaceID := range workspaceIDs {
		denied, err := s.projectsWhere(ctx, userID, workspaceID, func(ws workspaceLayers) bool {
			reads, src := decide(ws, read, noRules)
			return !reads && src.Kind == SourceRule
		})
		if err != nil {
			return projectAnswers{}, err
		}
		out.readDenied = append(out.readDenied, denied...)
	}
	if len(out.readDenied) == 0 {
		return out, nil
	}
	out.both = slices.DeleteFunc(slices.Clone(held), func(id string) bool { return slices.Contains(out.readDenied, id) })
	out.acting = slices.Clone(out.both)
	for _, workspaceID := range workspaceIDs {
		acting, err := s.projectsWhere(ctx, userID, workspaceID, func(ws workspaceLayers) bool {
			alone, _ := decideAlone(ws, action, noRules)
			return alone && slices.Contains(out.readDenied, ws.projectID)
		})
		if err != nil {
			return projectAnswers{}, err
		}
		out.acting = append(out.acting, acting...)
	}
	return out, nil
}

// docRules is the rules reaching userID on each of docIDs and its folder; a failed read refuses each doc.
func (s *Service) docRules(ctx context.Context, docIDs []string, userID string) map[string]*DocRules {
	own, err := rememberEach(ctx, docIDs, func(id string) any { return docRulesKey{id, userID} }, func(missing []string) (map[string]*DocRules, error) {
		return s.repo.DocRules(ctx, missing, userID)
	})
	if err != nil {
		own = make(map[string]*DocRules, len(docIDs))
		for _, id := range docIDs {
			own[id] = &DocRules{Doc: unreadRules(resourceTypeDoc, id)}
		}
	}
	return own
}

// resolveDoc resolves docID's workspace and project for the workspace- and project-scoped layers.
func (s *Service) resolveDoc(ctx context.Context, docID string) (workspaceID, projectID string) {
	scope := s.docScopes(ctx, []string{docID})[docID]
	return scope.WorkspaceID, scope.ProjectID
}

// docScopesIn is where each of docIDs lives: all in projectID when one is named, an unknown project counting as none.
func (s *Service) docScopesIn(ctx context.Context, projectID string, docIDs []string) map[string]DocScope {
	if projectID == "" {
		return s.docScopes(ctx, docIDs)
	}
	scope := DocScope{ProjectID: projectID}
	workspaceID, err := s.projectWorkspace(ctx, projectID)
	if err != nil {
		scope = DocScope{}
	}
	scope.WorkspaceID = workspaceID
	scopes := make(map[string]DocScope, len(docIDs))
	for _, id := range docIDs {
		scopes[id] = scope
	}
	return scopes
}

// docScopes is where each of docIDs lives; a doc it cannot resolve has an empty scope.
func (s *Service) docScopes(ctx context.Context, docIDs []string) map[string]DocScope {
	if s.docWorkspace == nil {
		return map[string]DocScope{}
	}
	scopes, err := rememberEach(ctx, docIDs, func(id string) any { return docKey{id} }, func(missing []string) (map[string]DocScope, error) {
		return s.docWorkspace.DocScopes(ctx, missing)
	})
	if err != nil {
		return map[string]DocScope{}
	}
	return scopes
}

// folderScope is where folderID lives; empty when it can't be resolved.
func (s *Service) folderScope(ctx context.Context, folderID string) DocScope {
	if s.docWorkspace == nil {
		return DocScope{}
	}
	scope, _ := remember(ctx, folderKey{folderID}, func() (DocScope, error) { //nolint:errcheck // an unresolved folder is the empty scope, which no workspace's rules reach
		return s.docWorkspace.FolderScope(ctx, folderID)
	})
	return scope
}

// DeleteByDoc has no FK to docs to rely on since resource_id spans every resource type.
func (s *Service) DeleteByDoc(ctx context.Context, docID string) error {
	if err := s.repo.DeleteByResource(ctx, resourceTypeDoc, docID); err != nil {
		return fmt.Errorf("delete overwrites %s: %w", docID, err)
	}
	return nil
}
