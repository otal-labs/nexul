package access

import (
	"context"
	"errors"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// The two older writes `grant` still means beside the three states.
const (
	// stateRevoke is a doc's grant=false: the allow goes and a Deny stays.
	stateRevoke = "revoke"
	// stateLift is a play's grant=true: the Deny goes and an Allow stays.
	stateLift = "lift"
)

// GrantState is the state an older write's grant means on resourceType, for a caller that sends no state.
func GrantState(resourceType string, grant bool) string {
	if resourceType == resourceTypePlay && grant {
		return stateLift
	}
	if resourceType == resourceTypePlay {
		return StateDeny
	}
	if grant {
		return StateAllow
	}
	return stateRevoke
}

// SetGrants sets actions to state for every (docID, userID) pair in one bulk operation (the permissions panel).
func (s *Service) SetGrants(ctx context.Context, actorID string, docIDs, userIDs []string, actions []permissions.Action, state string) error {
	return s.SetRules(ctx, actorID, resourceTypeDoc, docIDs, Targets{UserIDs: userIDs}, actions, state)
}

// SetPlayGrants sets actions to state for users on plays.
func (s *Service) SetPlayGrants(ctx context.Context, actorID string, playIDs, userIDs []string, actions []permissions.Action, state string) error {
	return s.SetRules(ctx, actorID, resourceTypePlay, playIDs, Targets{UserIDs: userIDs}, actions, state)
}

// Targets are whom a write's rules name: people by account id, and roles by id.
type Targets struct {
	UserIDs []string
	RoleIDs []string
}

// ruleWrite is one rule on one resource as it will be stored, naming a person or a role; existed is whether it was, and
// wasAllow and wasDeny what it held.
type ruleWrite struct {
	resourceID, target, targetID string
	allow, deny                  permissions.Set
	existed                      bool
	wasAllow, wasDeny            permissions.Set
}

// changed is whether storing w leaves the rule different from what it was.
func (w ruleWrite) changed() bool {
	return !w.existed || !slices.Equal(w.allow, w.wasAllow) || !slices.Equal(w.deny, w.wasDeny)
}

// rule is w as the write's answer names it.
func (w ruleWrite) rule() ChangedRule {
	r := ChangedRule{ResourceID: w.resourceID, Target: w.target, Allow: w.allow, Deny: w.deny}
	if w.target == TargetRole {
		r.RoleID = w.targetID
		return r
	}
	r.UserID = w.targetID
	return r
}

// SetRules sets actions to state on every resource for every target, checking every write before storing any: the
// actor manages each resource (permissions:write on a doc or folder, plays:write on a play, Manage this project's
// access on a project, stacks:write on a stack, channels:write on a channel), each action is one the resource's rules may set, each role is the
// resource's workspace's, and the actor holds there each action the write allows or lifts a Deny on (ADR 0088).
func (s *Service) SetRules(ctx context.Context, actorID, resourceType string, resourceIDs []string, to Targets, actions []permissions.Action, state string) error {
	_, err := s.ApplyRules(ctx, actorID, resourceType, resourceIDs, to, actions, state)
	return err
}

// ApplyRules is SetRules answering with each rule the write left different, so a revoke where no rule is reads as no change.
func (s *Service) ApplyRules(ctx context.Context, actorID, resourceType string, resourceIDs []string, to Targets, actions []permissions.Action, state string) (Changes, error) {
	if err := checkWrite(actorID, resourceType, resourceIDs, to, actions, state); err != nil {
		return Changes{}, err
	}
	if resourceType == resourceTypeComputer {
		if err := checkComputerWrite(to, state); err != nil {
			return Changes{}, err
		}
	}
	mays := make([]mayWrite, 0, len(resourceIDs))
	for _, id := range resourceIDs {
		may, err := s.mayWriteRules(ctx, actorID, resourceType, id, to, actions, state)
		if err != nil {
			return Changes{}, err
		}
		mays = append(mays, may)
	}
	var out Changes
	err := s.repo.ChangeRules(ctx, func(rules RuleTx) error {
		var err error
		out, err = changeRules(ctx, rules, actorID, resourceType, mays, to, actions, state)
		return err
	})
	if err != nil {
		return Changes{}, err
	}
	return out, nil
}

// changeRules moves actions to state on each target's rule as the transaction reads it, so a change made at the same
// moment is kept; a Fallback where no rule is changes nothing and writes nothing.
func changeRules(ctx context.Context, rules RuleTx, actorID, resourceType string, mays []mayWrite, to Targets, actions []permissions.Action, state string) (Changes, error) {
	out := Changes{Rules: []ChangedRule{}}
	var writes []ruleWrite
	for _, may := range mays {
		for _, t := range to.each() {
			w, err := nextRule(ctx, rules, resourceType, may, t, actions, state)
			if err != nil {
				return Changes{}, err
			}
			if w.existed || len(w.allow)+len(w.deny) > 0 {
				writes = append(writes, w)
			}
		}
	}
	for _, w := range writes {
		event := GrantEvent{ResourceType: resourceType, ResourceID: w.resourceID, Target: w.target, ActorID: actorID}
		if w.target == TargetRole {
			event.RoleID = w.targetID
		}
		if w.target == TargetPerson {
			event.UserID = w.targetID
		}
		outbox := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicGrantChanged, Payload: event}
		if resourceType == resourceTypeComputer {
			outbox = computerGrantEvent(w.resourceID, actorID, w.targetID, actorID, w.allow)
		}
		if err := store(ctx, rules, resourceType, w, outbox); err != nil {
			return Changes{}, fmt.Errorf("set overwrite %s/%s/%s: %w", resourceType, w.resourceID, w.targetID, err)
		}
		if w.changed() {
			out.Rules = append(out.Rules, w.rule())
		}
	}
	out.Changed = len(out.Rules)
	return out, nil
}

// checkWrite refuses a write missing what it needs, or setting what the resource's rules may not.
func checkWrite(actorID, resourceType string, resourceIDs []string, to Targets, actions []permissions.Action, state string) error {
	if actorID == "" {
		return fmt.Errorf("%w: actor is required", apperrs.ErrUnauthorized)
	}
	if len(resourceIDs) == 0 || len(to.UserIDs)+len(to.RoleIDs) == 0 || len(actions) == 0 {
		return fmt.Errorf("%w: at least one resource, one person or role, and one action are required", apperrs.ErrInvalid)
	}
	if !slices.Contains([]string{StateAllow, StateFallback, StateDeny, stateRevoke, stateLift}, state) {
		return fmt.Errorf("%w: state %q is not allow, fallback, or deny", apperrs.ErrInvalid, state)
	}
	return checkRuleActions(resourceType, actions)
}

// mayWrite is what an actor may do to one resource's rules, read before the write transaction so it holds no lock:
// the actions they hold there, and for a computer the people who share a workspace with them.
type mayWrite struct {
	resourceID string
	held       permissions.Set
	shares     []string
}

// mayWriteRules refuses an actor who doesn't manage the resource's rules, and reads what the ones to come may give.
func (s *Service) mayWriteRules(ctx context.Context, actorID, resourceType, resourceID string, to Targets, actions []permissions.Action, state string) (mayWrite, error) {
	may := mayWrite{resourceID: resourceID}
	if err := s.requireOpens(ctx, actorID, resourceType, resourceID); err != nil {
		return may, err
	}
	ok, err := s.canManage(ctx, actorID, resourceType, resourceID)
	if err != nil {
		return may, err
	}
	if !ok {
		return may, fmt.Errorf("%w: manage permission required on %s %s", apperrs.ErrForbidden, resourceType, resourceID)
	}
	if err := s.checkArea(resourceType, resourceID, actions); err != nil {
		return may, err
	}
	if err := s.requireRolesOf(ctx, resourceType, resourceID, to.RoleIDs); err != nil {
		return may, err
	}
	if resourceType == resourceTypeComputer {
		if may.shares, err = s.sharesWith(ctx, actorID, to.UserIDs); err != nil {
			return may, err
		}
	}
	// A Deny gives nobody anything, and neither does taking an Allow back.
	if state == StateDeny || state == stateRevoke {
		return may, nil
	}
	for _, a := range actions {
		if s.holds(ctx, actorID, resourceType, resourceID, a) {
			may.held = may.held.With(a)
		}
	}
	return may, nil
}

// each is every target as a (target type, id) pair, people first.
func (t Targets) each() [][2]string {
	out := make([][2]string, 0, len(t.UserIDs)+len(t.RoleIDs))
	for _, id := range t.UserIDs {
		out = append(out, [2]string{TargetPerson, id})
	}
	for _, id := range t.RoleIDs {
		out = append(out, [2]string{TargetRole, id})
	}
	return out
}

// ruleTypes are the entities rules sit on.
var ruleTypes = []string{resourceTypeDoc, resourceTypeFolder, resourceTypePlay, resourceTypeProject, resourceTypeChannel, resourceTypeStack, resourceTypeInstanceArea, resourceTypeComputer, resourceTypeMachine}

// errNotARuleType refuses a resource_type no rule sits on.
func errNotARuleType(resourceType string) error {
	return fmt.Errorf("%w: resource_type %q is not doc, folder, play, project, channel, stack, computer, machine, or instance_area", apperrs.ErrInvalid, resourceType)
}

// onlyActions are the actions each entity's rules may set, and how a refusal says so.
var onlyActions = map[string]struct {
	actions []permissions.Action
	says    string
}{
	resourceTypePlay:    {playActions, "plays:read, plays:run, plays:write and plays:delete"},
	resourceTypeProject: {projectActions, "projects:open and project-area actions"},
	resourceTypeFolder:  {docActions, "the docs actions and permissions:write"},
	resourceTypeStack:   {stackActions, "the stacks and deploys actions"},
	resourceTypeChannel: {channelActions, "channels:read and channels:post"},
	resourceTypeMachine: {permissions.MachineActions, "machines:see, machines:deploy, machines:write, machines:delete and machines:shell"},
}

// checkRuleActions refuses an action resourceType's rules may not set: a play's rules set See, Run, Edit and Delete, a project's In this
// project and the project-area actions, a folder's the docs actions and their access, a channel's read and post, a stack's
// the stacks and deploys actions, an instance area's its own actions (checkArea), a computer's its four permissions and nothing else.
func checkRuleActions(resourceType string, actions []permissions.Action) error {
	if !slices.Contains(ruleTypes, resourceType) {
		return errNotARuleType(resourceType)
	}
	for _, a := range actions {
		if slices.Contains(permissions.ComputerActions, a) != (resourceType == resourceTypeComputer) {
			return fmt.Errorf("%w: a computer's rules set computers:see, computers:run_agents, computers:run_commands and computers:read_logs, and only they", apperrs.ErrInvalid)
		}
		if a == permissions.ProjectsOpen && resourceType != resourceTypeProject {
			return fmt.Errorf("%w: projects:open is set only on a project", apperrs.ErrInvalid)
		}
		if a == permissions.MachinesSee && resourceType != resourceTypeMachine {
			return fmt.Errorf("%w: machines:see is set only on a machine", apperrs.ErrInvalid)
		}
		if only, ok := onlyActions[resourceType]; ok && !slices.Contains(only.actions, a) {
			return fmt.Errorf("%w: %s is not set on a %s; its rules set %s", apperrs.ErrInvalid, a, resourceType, only.says)
		}
	}
	return nil
}

// requireRolesOf refuses a role from outside the workspace the resource lives in, whose rule would reach nobody there.
func (s *Service) requireRolesOf(ctx context.Context, resourceType, resourceID string, roleIDs []string) error {
	if len(roleIDs) == 0 {
		return nil
	}
	workspaceID := ""
	if !anyWorkspace(resourceType) {
		workspaceID = s.workspaceOf(ctx, resourceType, resourceID)
	}
	for _, roleID := range roleIDs {
		if s.roleWorkspace == nil {
			return fmt.Errorf("%w: no role lookup wired", apperrs.ErrForbidden)
		}
		got, err := s.roleWorkspace.WorkspaceIDForRole(ctx, roleID)
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return fmt.Errorf("resolve role %s: %w", roleID, err)
		}
		if err != nil || (got != workspaceID && !anyWorkspace(resourceType)) {
			return fmt.Errorf("%w: role %s is not a role of this %s's workspace", apperrs.ErrNotFound, roleID, resourceType)
		}
	}
	return nil
}

// anyWorkspace is whether a rule on resourceType may name a role of any workspace: an instance area and a machine belong
// to no workspace, so a role of any workspace reaches its holders there.
func anyWorkspace(resourceType string) bool {
	return resourceType == resourceTypeInstanceArea || resourceType == resourceTypeMachine
}

func store(ctx context.Context, rules RuleTx, resourceType string, w ruleWrite, event eventbus.OutboxEvent) error {
	if w.target == TargetRole {
		return rules.SetRole(ctx, resourceType, w.resourceID, w.targetID, w.allow, w.deny, event)
	}
	return rules.Set(ctx, resourceType, w.resourceID, w.targetID, w.allow, w.deny, event)
}

// nextRule is the target's rule on the resource with actions moved to state, refused when it allows or lifts a Deny on
// an action the actor doesn't hold there.
func nextRule(ctx context.Context, rules RuleTx, resourceType string, may mayWrite, target [2]string, actions []permissions.Action, state string) (ruleWrite, error) {
	w := ruleWrite{resourceID: may.resourceID, target: target[0], targetID: target[1]}
	existing, err := existingRule(ctx, rules, resourceType, w.resourceID, w.target, w.targetID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return w, fmt.Errorf("get overwrite %s/%s/%s: %w", resourceType, w.resourceID, w.targetID, err)
	}
	if err == nil {
		w.allow, w.deny, w.existed = existing.Allow, existing.Deny, true
		w.wasAllow, w.wasDeny = existing.Allow, existing.Deny
	}
	for _, a := range actions {
		allow, deny := moveTo(w.allow, w.deny, a, state)
		gives := (allow.Has(a) && !w.allow.Has(a)) || (w.deny.Has(a) && !deny.Has(a))
		if gives && !may.held.Has(a) {
			return w, fmt.Errorf("%w: you can't allow, or lift a Deny on, %s: you don't hold it on this %s", apperrs.ErrForbidden, a, resourceType)
		}
		w.allow, w.deny = allow, deny
	}
	if resourceType != resourceTypeComputer {
		return w, nil
	}
	w.allow, w.deny = computerRule(w.allow, actions, state), nil
	if len(w.allow) > 0 && !slices.Contains(may.shares, w.targetID) {
		return w, fmt.Errorf("%w: %s shares no workspace with you", apperrs.ErrInvalid, w.targetID)
	}
	return w, nil
}

func existingRule(ctx context.Context, rules RuleTx, resourceType, resourceID, target, targetID string) (*Overwrite, error) {
	if target == TargetRole {
		return rules.GetRole(ctx, resourceType, resourceID, targetID)
	}
	return rules.Get(ctx, resourceType, resourceID, targetID)
}

func moveTo(allow, deny permissions.Set, a permissions.Action, state string) (permissions.Set, permissions.Set) {
	switch state {
	case StateAllow:
		return allow.With(a), deny.Without(a)
	case StateDeny:
		return allow.Without(a), deny.With(a)
	case stateRevoke:
		return allow.Without(a), deny
	case stateLift:
		return allow, deny.Without(a)
	}
	return allow.Without(a), deny.Without(a)
}
