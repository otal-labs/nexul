package access

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// RequireRoleRules refuses giving any of workspaceID's roleIDs whose rules reach beyond the workspace, onto a machine, an
// instance area or the internet, unless actorID holds there what they allow; what a role opens inside the workspace is
// free to give. Taking one away also takes holding what its rules deny, on anything, since that hands it back (ADR 0148).
// The workspace's Owner is never refused. The refusal names no resource, which the actor may not be allowed to see.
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
	checked := checkedRules(rules, taking)
	if len(checked) == 0 {
		return nil
	}
	return opensNoMore(checked, s.holdsOnEach(ctx, actorID, workspaceID, checked))
}

// publishActions put what is in the workspace in front of anyone on the internet.
var publishActions = []permissions.Action{permissions.DocsPublish, permissions.StacksPublish, permissions.TicketsPublish}

// reachesOut is the part of what a rule on resourceType allows that reaches beyond the workspace: everything on a machine
// or an instance area, and publishing on anything else. A stack's rule is the workspace's: starting its deploy asks Deploy
// to on the machine of whoever starts it (ADR 0151), which the rule doesn't give.
func reachesOut(resourceType string, allow permissions.Set) permissions.Set {
	if resourceType == resourceTypeMachine || resourceType == resourceTypeInstanceArea {
		return allow
	}
	return slices.DeleteFunc(slices.Clone(allow), func(a permissions.Action) bool { return !slices.Contains(publishActions, a) })
}

// checkedRules is what of the roles' rules giving them asks the giver to hold, and with taking set what they deny too; a
// rule nothing is asked of is left out.
func checkedRules(rules []*Overwrite, taking bool) []*Overwrite {
	var out []*Overwrite
	for _, r := range rules {
		c := &Overwrite{ResourceType: r.ResourceType, ResourceID: r.ResourceID, Allow: reachesOut(r.ResourceType, r.Allow)}
		if taking {
			c.Deny = r.Deny
		}
		if len(c.Allow)+len(c.Deny) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// opensNoMore refuses the first action the checked rules allow or deny that isn't held where the rule sits.
func opensNoMore(checked []*Overwrite, holds holdsOn) error {
	for _, r := range checked {
		if a, missing := firstMissing(r.Allow, r.ResourceType, r.ResourceID, holds); missing {
			return permissions.RuleNotHeldError{Action: a, On: oneOf(r.ResourceType)}
		}
		if a, missing := firstMissing(r.Deny, r.ResourceType, r.ResourceID, holds); missing {
			return permissions.RuleNotHeldError{Action: a, On: oneOf(r.ResourceType), Denies: true}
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

// holdsOnEach is holds over the resources of rules, at a cost that does not grow with their number. A trashed doc answers
// as it did before the trash, which a restore brings back; a play or a channel the actor can't see holds nothing for
// them, as when they write a rule on it.
func (s *Service) holdsOnEach(ctx context.Context, actorID, workspaceID string, rules []*Overwrite) holdsOn {
	on := map[string][]string{}
	for _, r := range rules {
		on[r.ResourceType] = append(on[r.ResourceType], r.ResourceID)
	}
	for kind, ids := range on {
		slices.Sort(ids)
		on[kind] = slices.Compact(ids)
	}
	s.readAhead(ctx, actorID, on)
	docs := map[permissions.Action]map[string]bool{}
	projects := map[permissions.Action][]string{}
	return func(resourceType, resourceID string, action permissions.Action) bool {
		if resourceType == resourceTypeDoc {
			if docs[action] == nil {
				docs[action] = s.canDocs(ctx, actorID, "", on[resourceTypeDoc], action, true)
			}
			return docs[action][resourceID]
		}
		if resourceType == resourceTypeProject {
			if _, read := projects[action]; !read {
				projects[action], _ = s.ProjectsWith(ctx, actorID, workspaceID, action) //nolint:errcheck // a failed read holds nothing: access fails closed
			}
			return slices.Contains(projects[action], resourceID)
		}
		hides := resourceType == resourceTypePlay || resourceType == resourceTypeChannel
		if hides && s.requireOpens(ctx, actorID, resourceType, resourceID) != nil {
			return false
		}
		return s.holds(ctx, actorID, resourceType, resourceID, action)
	}
}

// readAhead reads into the request's memo what holds asks about each folder, stack, channel and play in on: where it
// lives, the rules reaching actorID on it, and its project's. One that fails here is read again, and refused, by holds.
//
//nolint:errcheck // a read that fails here is made again by holds, which fails closed
func (s *Service) readAhead(ctx context.Context, actorID string, on map[string][]string) {
	projects := map[string][]string{}
	in := func(workspaceID, projectID string) {
		if projectID != "" && !slices.Contains(projects[workspaceID], projectID) {
			projects[workspaceID] = append(projects[workspaceID], projectID)
		}
	}
	folders, _ := rememberEach(ctx, on[resourceTypeFolder], func(id string) any { return folderKey{id} }, func(ids []string) (map[string]DocScope, error) { return s.repo.FolderScopes(ctx, ids) })
	ruled := map[string][]string{resourceTypeStack: on[resourceTypeStack], resourceTypeChannel: on[resourceTypeChannel], resourceTypePlay: on[resourceTypePlay]}
	around := map[string]bool{}
	for id, scope := range folders {
		in(scope.WorkspaceID, scope.ProjectID)
		around[id] = true
		for _, folder := range scope.Folders {
			around[folder] = true
		}
	}
	ruled[resourceTypeFolder] = slices.Collect(maps.Keys(around))
	stacks, _ := rememberEach(ctx, on[resourceTypeStack], func(id string) any { return stackKey{id} }, func(ids []string) (map[string]StackScope, error) { return s.repo.StackScopes(ctx, ids) })
	for _, scope := range stacks {
		in(scope.WorkspaceID, scope.ProjectID)
	}
	_, _ = rememberEach(ctx, on[resourceTypeChannel], func(id string) any { return channelKey{id} }, func(ids []string) (map[string]ChannelScope, error) { return s.repo.ChannelScopes(ctx, ids) })
	_, _ = rememberEach(ctx, on[resourceTypePlay], func(id string) any { return playKey{id} }, func(ids []string) (map[string]string, error) { return s.repo.PlayWorkspaces(ctx, ids) })
	for kind, ids := range ruled {
		if len(ids) > 0 {
			_, _ = s.rulesOn(ctx, kind, ids, actorID)
		}
	}
	for workspaceID, ids := range projects {
		_, _ = s.layerRules(ctx, actorID, workspaceID, s.roleIDsIn(ctx, actorID, workspaceID), ids)
	}
}
