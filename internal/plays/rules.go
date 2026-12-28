package plays

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
)

// TopicRulesChanged is a workspace's rules for agents gaining or losing one (ADR 0510).
const TopicRulesChanged = "play.rules_changed"

// MaxRunRules caps a workspace's rules, those of its projects included: each is read on every tool call a run makes.
const MaxRunRules = 100

// errRemoveOnDevice refuses taking a rule off with a token, so an agent never loosens what holds the next one.
var errRemoveOnDevice = fmt.Errorf("%w: a rule for agents is removed in Nexul's web app, signed in as yourself", apperrs.ErrForbidden)

// RunRule is one rule the runs Nexul starts are held to; without a project it holds the whole workspace's.
type RunRule struct {
	toolrules.Rule
	WorkspaceID string    `json:"workspace_id"`
	ProjectID   string    `json:"project_id" jsonschema:"Empty for every project."`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

// RulesChangedEvent never carries the rule: a project's may name what others can't see.
type RulesChangedEvent struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id" jsonschema:"Empty for a rule of the whole workspace."`
	RuleID      string `json:"rule_id"`
	Action      string `json:"action" enum:"added,removed"`
	ActorID     string `json:"actor_id"`
}

// RuleRepo stores the rules, each write with its event in one transaction.
type RuleRepo interface {
	// ListRunRules returns a workspace's rules, those of its projects included, oldest first.
	ListRunRules(ctx context.Context, workspaceID string) ([]RunRule, error)
	GetRunRule(ctx context.Context, id string) (RunRule, error)
	AddRunRule(ctx context.Context, r RunRule, evt eventbus.OutboxEvent) error
	RemoveRunRule(ctx context.Context, id string, evt eventbus.OutboxEvent) error
}

// SetRules wires the rules for agents; without them no run is held to any.
func (r *Runner) SetRules(repo RuleRepo) { r.rules = repo }

func (r *Runner) requireRules(ctx context.Context, workspaceID string, action permissions.Action) error {
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if r.rules == nil {
		return fmt.Errorf("%w: rules for agents are not available on this server", apperrs.ErrNotFound)
	}
	if err := allowed(ctx, r.perm, actorID(ctx), workspaceID, action, "", "", fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)); err != nil {
		return err
	}
	return nil
}

// ListRunRules returns the workspace's rules, a project's only to whoever is in it (plays:read).
func (r *Runner) ListRunRules(ctx context.Context, workspaceID string) ([]RunRule, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if err := r.requireRules(ctx, workspaceID, permissions.PlaysRead); err != nil {
		return nil, err
	}
	rules, err := r.rules.ListRunRules(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the rules for agents of workspace %s: %w", workspaceID, err)
	}
	in := map[string]bool{"": true}
	return slices.DeleteFunc(rules, func(rule RunRule) bool {
		if _, asked := in[rule.ProjectID]; !asked {
			in[rule.ProjectID] = r.inProject(ctx, workspaceID, rule.ProjectID)
		}
		return !in[rule.ProjectID]
	}), nil
}

func (r *Runner) inProject(ctx context.Context, workspaceID, projectID string) bool {
	return r.perm.HasPermission(ctx, actorID(ctx), workspaceID, permissions.Member, resourceTypeProject, projectID)
}

// AddRunRule adds a rule to the workspace, or to one project of it (plays:rules). A rule only ever refuses, so adding one
// never lets a run do more. Runs already going keep the rules they started with.
func (r *Runner) AddRunRule(ctx context.Context, workspaceID, projectID string, rule toolrules.Rule) (RunRule, error) {
	workspaceID, projectID = strings.TrimSpace(workspaceID), strings.TrimSpace(projectID)
	if err := r.requireRules(ctx, workspaceID, permissions.PlaysRules); err != nil {
		return RunRule{}, err
	}
	rule, err := rule.Clean()
	if err != nil {
		return RunRule{}, err
	}
	if projectID != "" {
		of, err := r.projects.WorkspaceForProject(ctx, projectID)
		if err != nil {
			return RunRule{}, fmt.Errorf("resolve workspace for project %s: %w", projectID, err)
		}
		if of != workspaceID || !r.inProject(ctx, workspaceID, projectID) {
			return RunRule{}, fmt.Errorf("get project %s: %w", projectID, apperrs.ErrNotFound)
		}
	}
	defer r.adding.Take(workspaceID)()
	have, err := r.rules.ListRunRules(ctx, workspaceID)
	if err != nil {
		return RunRule{}, fmt.Errorf("list the rules for agents of workspace %s: %w", workspaceID, err)
	}
	if len(have) >= MaxRunRules {
		return RunRule{}, fmt.Errorf("%w: a workspace has at most %d rules for agents; remove one first", apperrs.ErrConflict, MaxRunRules)
	}
	if slices.ContainsFunc(have, func(h RunRule) bool {
		return h.ProjectID == projectID && h.Kind == rule.Kind && h.Pattern == rule.Pattern
	}) {
		return RunRule{}, fmt.Errorf("%w: that rule is there already", apperrs.ErrConflict)
	}
	rule.ID = ids.New()
	added := RunRule{Rule: rule, WorkspaceID: workspaceID, ProjectID: projectID, CreatedBy: actorID(ctx), CreatedAt: r.now().UTC().Truncate(time.Second)}
	if err := r.rules.AddRunRule(ctx, added, rulesChanged(added, "added", added.CreatedBy)); err != nil {
		return RunRule{}, fmt.Errorf("add a rule for agents to workspace %s: %w", workspaceID, err)
	}
	return added, nil
}

// RemoveRunRule takes a rule off for the runs that start from now on (plays:rules), which only a person on their own device does.
func (r *Runner) RemoveRunRule(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	if r.rules == nil {
		return fmt.Errorf("%w: rules for agents are not available on this server", apperrs.ErrNotFound)
	}
	rule, err := r.rules.GetRunRule(ctx, strings.TrimSpace(id))
	if err != nil {
		return fmt.Errorf("get rule %s: %w", id, err)
	}
	if !r.perm.HasPermission(ctx, actorID(ctx), rule.WorkspaceID, permissions.PlaysRead, "", "") || rule.ProjectID != "" && !r.inProject(ctx, rule.WorkspaceID, rule.ProjectID) {
		return fmt.Errorf("get rule %s: %w", id, apperrs.ErrNotFound)
	}
	if err := r.requireRules(ctx, rule.WorkspaceID, permissions.PlaysRules); err != nil {
		return err
	}
	if err := r.rules.RemoveRunRule(ctx, rule.ID, rulesChanged(rule, "removed", actorID(ctx))); err != nil {
		return fmt.Errorf("remove rule %s: %w", id, err)
	}
	return nil
}

func rulesChanged(r RunRule, action, actor string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicRulesChanged, Payload: RulesChangedEvent{
		WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, RuleID: r.ID, Action: action, ActorID: actor,
	}}
}

// RuleTry is what to test against a workspace's rules, with a rule that is not saved yet when one is given.
type RuleTry struct {
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	Command     string `json:"command"`
	Path        string `json:"path"`
	// Rule is the unsaved rule; an empty pattern tests the saved ones alone.
	Rule toolrules.Rule `json:"rule"`
}

// RuleTried is the rule that would refuse the call, nil when none would.
type RuleTried struct {
	RefusedBy *toolrules.Rule `json:"refused_by"`
	// OnlyIfThere is a refusal that takes a file: a bare word such as build is a path only where a file of that name is.
	OnlyIfThere bool `json:"only_if_there"`
}

// maxRuleTry caps a tested command or path.
const maxRuleTry = 4000

// TryRunRules says which rule would refuse a command or a file, with the same code a computer checks a call with. Relative
// paths are read against a made-up checkout, since no computer is asked.
func (r *Runner) TryRunRules(ctx context.Context, try RuleTry) (RuleTried, error) {
	saved, err := r.ListRunRules(ctx, try.WorkspaceID)
	if err != nil {
		return RuleTried{}, err
	}
	if strings.TrimSpace(try.Command)+strings.TrimSpace(try.Path) == "" || utf8.RuneCountInString(try.Command)+utf8.RuneCountInString(try.Path) > maxRuleTry {
		return RuleTried{}, fmt.Errorf("%w: test a command or a path of 1 to %d characters", apperrs.ErrInvalid, maxRuleTry)
	}
	rules := rulesOf(saved, try.ProjectID)
	if strings.TrimSpace(try.Rule.Pattern) != "" {
		draft, err := try.Rule.Clean()
		if err != nil {
			return RuleTried{}, err
		}
		rules = append(rules, draft)
	}
	if len(rules) == 0 { // then nothing is checked, not even whether a command can be read
		return RuleTried{}, nil
	}
	input, err := json.Marshal(map[string]string{"command": try.Command, "path": try.Path})
	if err != nil {
		return RuleTried{}, fmt.Errorf("encode the call to test: %w", err)
	}
	call := toolrules.Call{Tool: "Bash", Input: input, Cwd: "/home/alice/project", Home: "/home/alice"}
	refusedBy, err := toolrules.Check(rules, call)
	if err != nil || refusedBy != nil {
		return RuleTried{RefusedBy: refusedBy}, err
	}
	call.Find = func(name string) []string { return []string{name} }
	refusedBy, err = toolrules.Check(rules, call)
	return RuleTried{RefusedBy: refusedBy, OnlyIfThere: refusedBy != nil}, err
}

func rulesOf(rules []RunRule, projectID string) []toolrules.Rule {
	var out []toolrules.Rule
	for _, r := range rules {
		if r.ProjectID == "" || r.ProjectID == projectID {
			out = append(out, r.Rule)
		}
	}
	return out
}

// RulesFor is the server's seam for a starting run: the workspace's rules and its project's, whoever starts it. A run outside
// any project has the workspace's alone.
func (r *Runner) RulesFor(ctx context.Context, workspaceID, projectID string) ([]toolrules.Rule, error) {
	if r.rules == nil {
		return nil, nil
	}
	if projectID != "" {
		of, err := r.projects.WorkspaceForProject(ctx, projectID)
		if err != nil {
			return nil, fmt.Errorf("resolve workspace for project %s: %w", projectID, err)
		}
		workspaceID = of
	}
	rules, err := r.rules.ListRunRules(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the rules for agents of workspace %s: %w", workspaceID, err)
	}
	return rulesOf(rules, projectID), nil
}
