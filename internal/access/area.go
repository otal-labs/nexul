package access

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// resourceTypeInstanceArea keys an instance area's rules by resource_id = the area's key (ADR 0148).
const resourceTypeInstanceArea = "instance_area"

// SetInstanceAreas wires the workspace whose Owner is the instance Owner, the one person who writes an instance area's
// rules, and the connectors' areas beside the fixed ones.
func (s *Service) SetInstanceAreas(ownerWorkspaceID string, connectors []permissions.InstanceArea) {
	s.ownerWorkspace, s.connectorAreas = ownerWorkspaceID, connectors
}

// InstanceAreas is every instance area a rule may sit on, the connectors' last.
func (s *Service) InstanceAreas() []permissions.InstanceArea {
	return append(permissions.InstanceAreas(), s.connectorAreas...)
}

func (s *Service) instanceArea(key string) (permissions.InstanceArea, bool) {
	i := slices.IndexFunc(s.InstanceAreas(), func(a permissions.InstanceArea) bool { return a.Key == key })
	if i < 0 {
		return permissions.InstanceArea{}, false
	}
	return s.InstanceAreas()[i], true
}

// IsInstanceOwner reports whether userID holds the Owner role of the default workspace (ADR 0088).
func (s *Service) IsInstanceOwner(ctx context.Context, userID string) (bool, error) {
	if userID == "" || s.ownerWorkspace == "" {
		return false, nil
	}
	return s.IsOwner(ctx, userID, s.ownerWorkspace)
}

// InstanceOwners is the people holding the Owner role of the default workspace.
func (s *Service) InstanceOwners(ctx context.Context) ([]string, error) {
	return s.peopleWho(ctx, s.IsInstanceOwner)
}

// RequireArea checks the caller on ctx holds action on the instance area keyed area; a forbidden answer names its
// source. The server's own calls pass.
func (s *Service) RequireArea(ctx context.Context, area string, action permissions.Action) error {
	userID, checked := caller(ctx)
	if !checked {
		return nil
	}
	held, src, err := s.decideArea(ctx, userID, area, action, true)
	if err != nil {
		return err
	}
	if !held {
		return s.refusal(ctx, action, src)
	}
	return nil
}

// HoldsArea reports whether userID holds action on the instance area keyed area: the instance Owner always, otherwise
// the roles they hold in any workspace, then the area's rules for those roles, of which Allow wins, then the rule
// naming them (ADR 0148, ADR 0151). An empty area answers from the roles alone, and from any Owner for an action that
// belongs to no instance area.
func (s *Service) HoldsArea(ctx context.Context, userID, area string, action permissions.Action) (bool, error) {
	held, _, err := s.decideArea(ctx, userID, area, action, true)
	return held, err
}

// decideArea is HoldsArea with its source; with own false, the area's rule naming userID holds action at Fallback.
func (s *Service) decideArea(ctx context.Context, userID, area string, action permissions.Action, own bool) (bool, Source, error) {
	if src, kept := keptFromAreas(ctx, userID, area, action); kept {
		return false, src, nil
	}
	workspaceIDs, err := s.workspacesOf(ctx, userID)
	if err != nil {
		return false, Source{}, err
	}
	allowed, src := false, sourceOf(SourceRole, resourceTypeWorkspace, "", TargetPerson, userID, false)
	var roleIDs []string
	ownsAnother := false
	checked, unread := permissions.WithUnread(ctx)
	for _, workspaceID := range workspaceIDs {
		ws := s.layers(checked, userID, workspaceID, "")
		if ws.owner && s.ownerHolds(workspaceID, area, action) {
			held, src := decide(ws, action, noRules)
			return held, src, nil
		}
		ownsAnother = ownsAnother || ws.owner
		roleIDs = append(roleIDs, ws.roles.roleIDs()...)
		if allowed {
			continue
		}
		// The source is the first workspace whose roles grant it, else the last one where they hold a role.
		if held, from := ws.granted(action); held || len(ws.roles.roleIDs()) > 0 {
			allowed, src = held, from
		}
	}
	if ownsAnother && !allowed {
		src = sourceOf(SourceInstanceOwner, resourceTypeInstanceArea, area, TargetPerson, userID, false)
	}
	if area == "" {
		return allowed, src, unread()
	}
	rules, err := remember(ctx, typeRulesKey{resourceTypeInstanceArea, userID}, func() (map[string]*Rules, error) {
		return s.repo.RulesOfType(ctx, resourceTypeInstanceArea, userID)
	})
	if err = cmp.Or(unread(), err); err != nil {
		return false, Source{}, fmt.Errorf("roles and instance area rules of %s: %w", userID, err)
	}
	r := rules[area]
	if !own {
		r = personAtFallback(r, action)
	}
	allowed, src = applyRules(allowed, src, r, roleIDs, action)
	return allowed, src, nil
}

// keptFromAreas is why the token behind a check about its own person holds action on no area: it is held to projects, or was
// not given the action.
func keptFromAreas(ctx context.Context, userID, area string, action permissions.Action) (Source, bool) {
	if scoped(ctx, userID) {
		return sourceOf(SourceNotInProject, resourceTypeInstanceArea, area, TargetPerson, userID, false), true
	}
	return tokenSource(userID), withheld(ctx, userID, action)
}

// ownerHolds is whether being Owner of workspaceID settles action on area: the default workspace's Owner holds every
// area, and any Owner holds an action that no instance area is about (ADR 0151).
func (s *Service) ownerHolds(workspaceID, area string, action permissions.Action) bool {
	return workspaceID == s.ownerWorkspace || (area == "" && permissions.AreaOf(action) != permissions.AreaInstance)
}

// onlyInstanceOwner words a refusal by another workspace's Owner role as the instance Owner's alone, leaving a rule's
// answer as it is.
func onlyInstanceOwner(src Source, area string) Source {
	if src.Kind != SourceRole || src.State != StateDeny {
		return src
	}
	return sourceOf(SourceInstanceOwner, resourceTypeInstanceArea, area, src.TargetType, src.TargetID, false)
}

// heldOnAnyArea is whether userID holds action on at least one area listing it, or from the roles alone when none does.
func (s *Service) heldOnAnyArea(ctx context.Context, userID string, action permissions.Action) (bool, error) {
	for _, area := range s.areasOf(action) {
		held, err := s.HoldsArea(ctx, userID, area, action)
		if err != nil || held {
			return held, err
		}
	}
	return false, nil
}

// heldEverywhere is whether userID holds action on every area listing it, or from the roles alone when none does, and a
// machine's action only while no machine denies them it, or See.
func (s *Service) heldEverywhere(ctx context.Context, userID string, action permissions.Action) (bool, error) {
	for _, area := range s.areasOf(action) {
		held, err := s.HoldsArea(ctx, userID, area, action)
		if err != nil || !held {
			return false, err
		}
	}
	if !slices.Contains(permissions.MachineActions, action) {
		return true, nil
	}
	denied, err := s.deniedOnAMachine(ctx, userID, action)
	return err == nil && !denied, err
}

// deniedOnAMachine is whether the rules reaching userID deny them action, or See, on some machine. One they can't see
// because no rule lets them is no Deny.
func (s *Service) deniedOnAMachine(ctx context.Context, userID string, action permissions.Action) (bool, error) {
	_, owner, err := s.instanceOwnerSource(ctx, userID)
	if err != nil || owner {
		return false, err
	}
	roleIDs, _, err := s.rolesAcross(ctx, userID)
	if err != nil {
		return false, err
	}
	machines, err := s.machineRules(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, rules := range machines {
		sees, _ := applyRules(true, Source{}, rules, roleIDs, permissions.MachinesSee)
		holds, _ := applyRules(true, Source{}, rules, roleIDs, action)
		if !sees || !holds {
			return true, nil
		}
	}
	return false, nil
}

// areasOf is the areas listing action, or the empty area, which answers from the roles alone, when none does.
func (s *Service) areasOf(action permissions.Action) []string {
	var areas []string
	for _, a := range s.InstanceAreas() {
		if slices.Contains(a.Actions, action) {
			areas = append(areas, a.Key)
		}
	}
	if len(areas) == 0 {
		return []string{""}
	}
	return areas
}

// checkArea refuses an instance-area rule on an unknown area, or setting an action the area's rules may not.
func (s *Service) checkArea(resourceType, key string, actions []permissions.Action) error {
	if resourceType != resourceTypeInstanceArea {
		return nil
	}
	area, ok := s.instanceArea(key)
	if !ok {
		return fmt.Errorf("%w: instance area %q", apperrs.ErrNotFound, key)
	}
	for _, a := range actions {
		if !slices.Contains(area.Actions, a) {
			return fmt.Errorf("%w: %s is not set on %s; its rules set %s", apperrs.ErrInvalid, a, area.Label, permissions.SetOf(area.Actions...))
		}
	}
	return nil
}

// explainArea answers each action an instance area's rules may set for userID; anyone explains their own, and only the
// instance Owner someone else's.
func (s *Service) explainArea(ctx context.Context, actorID, key, userID string) (*Explanation, error) {
	area, ok := s.instanceArea(key)
	if !ok {
		return nil, fmt.Errorf("%w: instance area %q", apperrs.ErrNotFound, key)
	}
	if userID != actorID {
		if err := s.requireInstanceOwner(ctx, actorID); err != nil {
			return nil, err
		}
	}
	n := s.namer(ctx)
	out := &Explanation{ResourceType: resourceTypeInstanceArea, ResourceID: key, UserID: userID, Effective: make([]Answer, 0, len(area.Actions))}
	for _, a := range area.Actions {
		held, src, err := s.decideArea(ctx, userID, key, a, true)
		if err != nil {
			return nil, err
		}
		inherited, from, err := s.decideArea(ctx, userID, key, a, false)
		if err != nil {
			return nil, err
		}
		out.Effective = append(out.Effective, Answer{Action: a, Verdict: Verdict{held, n.named(src)}, Fallback: Verdict{inherited, n.named(from)}})
	}
	return out, nil
}

// requireInstanceOwner refuses anyone but the instance Owner, who alone manages an instance area's access.
func (s *Service) requireInstanceOwner(ctx context.Context, actorID string) error {
	owner, err := s.IsInstanceOwner(ctx, actorID)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("%w: only the instance Owner manages an instance area's access", apperrs.ErrForbidden)
	}
	return nil
}

// explainRoleArea answers each action an instance area's rules may set for a holder of roleID alone, with the role's
// rule there and with it at Fallback; only the instance Owner asks.
func (s *Service) explainRoleArea(ctx context.Context, actorID, key, roleID string) (*Explanation, error) {
	area, ok := s.instanceArea(key)
	if !ok {
		return nil, fmt.Errorf("%w: instance area %q", apperrs.ErrNotFound, key)
	}
	if err := s.requireInstanceOwner(ctx, actorID); err != nil {
		return nil, err
	}
	ws, own, err := s.roleAlone(ctx, resourceTypeInstanceArea, key, roleID)
	if err != nil {
		return nil, err
	}
	instanceOwner := ws.owner && ws.workspaceID == s.ownerWorkspace
	ownsAnother := ws.owner && !instanceOwner
	ws.owner = instanceOwner
	n := s.namer(ctx)
	out := &Explanation{ResourceType: resourceTypeInstanceArea, ResourceID: key, RoleID: roleID, Effective: make([]Answer, 0, len(area.Actions))}
	for _, a := range area.Actions {
		with, src := decide(ws, a, func() []*Rules { return []*Rules{{Roles: own}} })
		without, from := decide(ws, a, func() []*Rules { return []*Rules{{Roles: atFallback(own, a)}} })
		if ownsAnother {
			src, from = onlyInstanceOwner(src, key), onlyInstanceOwner(from, key)
		}
		out.Effective = append(out.Effective, Answer{Action: a, Verdict: Verdict{with, n.named(src)}, Fallback: Verdict{without, n.named(from)}})
	}
	return out, nil
}
