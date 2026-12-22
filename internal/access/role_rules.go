package access

import (
	"context"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// RequireRoleRules refuses giving any of workspaceID's roleIDs unless actorID holds every action the roles' rules allow,
// where they allow it; taking one away also takes holding what its rules deny, since that hands it back (ADR 0148). The
// workspace's Owner is never refused. The refusal names no resource, which the actor may not be allowed to see.
func (s *Service) RequireRoleRules(ctx context.Context, actorID, workspaceID string, roleIDs []string, taking bool) error {
	if len(roleIDs) == 0 {
		return nil
	}
	ctx = s.memoized(ctx)
	owner, err := s.IsOwner(ctx, actorID, workspaceID)
	if err != nil {
		return fmt.Errorf("read what %s holds in workspace %s: %w", actorID, workspaceID, err)
	}
	if owner {
		return nil
	}
	rules, err := s.repo.EveryRuleOfRoles(ctx, roleIDs)
	if err != nil {
		return err
	}
	holds := s.holdsOnEach(ctx, actorID, workspaceID, rules)
	for _, r := range rules {
		if a, missing := firstMissing(r.Allow, r.ResourceType, r.ResourceID, holds); missing {
			return fmt.Errorf("%w: a rule of this role allows %s on %s, and you don't hold it there", apperrs.ErrForbidden, a, oneOf(r.ResourceType))
		}
		if !taking {
			continue
		}
		if a, missing := firstMissing(r.Deny, r.ResourceType, r.ResourceID, holds); missing {
			return fmt.Errorf("%w: a rule of this role denies %s on %s, and you don't hold it there", apperrs.ErrForbidden, a, oneOf(r.ResourceType))
		}
	}
	return nil
}

type holdsOn func(resourceType, resourceID string, action permissions.Action) bool

func firstMissing(actions permissions.Set, resourceType, resourceID string, holds holdsOn) (permissions.Action, bool) {
	i := slices.IndexFunc(actions, func(a permissions.Action) bool { return !holds(resourceType, resourceID, a) })
	if i < 0 {
		return "", false
	}
	return actions[i], true
}

func oneOf(resourceType string) string {
	if resourceType == resourceTypeInstanceArea {
		return "an instance area"
	}
	return "a " + resourceType
}

// holdsOnEach is holds over the resources of rules, reading each action once for all the projects and once for all the
// docs, the two a role has many rules on. A trashed doc answers as it did before the trash, which a restore brings back.
func (s *Service) holdsOnEach(ctx context.Context, actorID, workspaceID string, rules []*Overwrite) holdsOn {
	var docIDs []string
	for _, r := range rules {
		if r.ResourceType == resourceTypeDoc {
			docIDs = append(docIDs, r.ResourceID)
		}
	}
	docs := map[permissions.Action]map[string]bool{}
	projects := map[permissions.Action][]string{}
	return func(resourceType, resourceID string, action permissions.Action) bool {
		if resourceType == resourceTypeDoc {
			if docs[action] == nil {
				docs[action] = s.canDocs(ctx, actorID, "", docIDs, action, true)
			}
			return docs[action][resourceID]
		}
		if resourceType == resourceTypeProject {
			if _, read := projects[action]; !read {
				projects[action], _ = s.ProjectsWith(ctx, actorID, workspaceID, action) //nolint:errcheck // a failed read holds nothing: access fails closed
			}
			return slices.Contains(projects[action], resourceID)
		}
		return s.holds(ctx, actorID, resourceType, resourceID, action)
	}
}
