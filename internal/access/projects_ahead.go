package access

import (
	"context"
	"slices"
	"strings"
)

// readProjectsAhead puts in the memo, from one read each, what a list over workspaceIDs, all userID belongs to, asks of
// each in turn: its projects, and the rules on them that name userID or a role they hold there. It does so once until
// the next commit. What a failed read leaves out is read again by the check that needs it, which fails closed.
func (s *Service) readProjectsAhead(ctx context.Context, userID string, workspaceIDs []string) {
	if _, ok := ctx.Value(memoKey{}).(*Memo); !ok || len(workspaceIDs) < 2 {
		return
	}
	//nolint:errcheck // a failed read is not remembered, and each check then reads its own
	_, _ = remember(ctx, projectsAheadKey{userID}, func() (struct{}, error) {
		return struct{}{}, s.fillProjects(ctx, userID, workspaceIDs)
	})
}

func (s *Service) fillProjects(ctx context.Context, userID string, workspaceIDs []string) error {
	in, err := rememberEach(ctx, workspaceIDs, func(id string) any { return workspaceProjectsKey{id} }, func(missing []string) (map[string][]string, error) {
		return s.scopes.ProjectIDsIn(ctx, missing)
	})
	if err != nil {
		return err
	}
	var projectIDs, roleIDs []string
	heldAt := map[string][]string{}
	for _, workspaceID := range workspaceIDs {
		held := s.roleIDsIn(ctx, userID, workspaceID)
		roleIDs = append(roleIDs, held...)
		for _, projectID := range in[workspaceID] {
			projectIDs = append(projectIDs, projectID)
			heldAt[projectID] = held
		}
	}
	if len(projectIDs) == 0 {
		return nil
	}
	_, err = rememberEach(ctx, projectIDs, func(id string) any { return overwriteKey{resourceTypeProject, id, userID} }, func(missing []string) (map[string]*Overwrite, error) {
		return s.repo.OwnRules(ctx, userID, missing)
	})
	roled := slices.DeleteFunc(projectIDs, func(id string) bool { return len(heldAt[id]) == 0 })
	if err != nil || len(roled) == 0 {
		return err
	}
	key := func(id string) any { return roleRulesKey{resourceTypeProject, id, strings.Join(heldAt[id], "\x00")} }
	_, err = rememberEach(ctx, roled, key, func(missing []string) (map[string][]*Overwrite, error) {
		// A rule for a role held in another workspace may come along: applyRoleRules looks only at the roles held here.
		return s.repo.RoleRules(ctx, resourceTypeProject, missing, roleIDs)
	})
	return err
}
