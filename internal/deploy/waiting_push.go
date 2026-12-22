package deploy

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// What a waiting push waits for.
const (
	waitsForDeploy = "deploy"
	waitsForRunner = "runner"
	waitsToStart   = "start"
)

// WaitingPushView is the push a stack deploys next by itself, as whoever reads the stack's deploys sees it.
type WaitingPushView struct {
	Commit string    `json:"commit"`
	Branch string    `json:"branch"`
	Since  time.Time `json:"since"`
	// WaitsFor is deploy, the one under way that DeployID names; runner, one on the stack's machine that reads
	// Manager, a secrets manager; or start, when nothing holds it any more.
	WaitsFor string `json:"waits_for"`
	DeployID string `json:"deploy_id,omitempty"`
	Manager  string `json:"manager,omitempty"`
}

// waitingPushOf is the push that waits on stackID, nil for none. The caller has checked who may read the stack's deploys.
func (s *Service) waitingPushOf(ctx context.Context, stackID string) (*WaitingPushView, error) {
	push, err := s.repo.WaitingPush(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	view := &WaitingPushView{Commit: push.Ref, Since: push.Since, WaitsFor: waitsToStart}
	_, _, view.Branch = pushOf(push.RuleName)
	last, err := s.newestDeploy(ctx, stackID)
	if err != nil {
		return nil, err
	}
	if last.Status == StatusPending || last.Status == StatusRunning {
		view.WaitsFor, view.DeployID = waitsForDeploy, last.ID
		return view, nil
	}
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("get stack %s of a waiting push: %w", stackID, err)
	}
	if view.Manager, err = s.unreadManager(ctx, stack); err != nil {
		return nil, err
	}
	if view.Manager != "" {
		view.WaitsFor = waitsForRunner
	}
	return view, nil
}

// pushOf takes apart the name pushRule gives a push. An owner on another git host is acme@git.example.com, and a branch may
// hold an @ or a / of its own: a repository's name holds neither.
func pushOf(ruleName string) (owner, repo, branch string) {
	owner, rest, _ := strings.Cut(strings.TrimPrefix(ruleName, pushRulePrefix), "/")
	repo, branch, _ = strings.Cut(rest, "@")
	return owner, repo, branch
}

// stillWanted reports whether a push of push's branch would still be deployed to stack: by a rule of its own in place, or by
// its base's for a copy. Rules and the repository change while a push waits. It answers no in an archived workspace, whose
// pushes the caller leaves where they are.
func (s *Service) stillWanted(ctx context.Context, stack *Stack, push *WaitingPush) (bool, error) {
	owner, name, branch := pushOf(push.RuleName)
	bases, err := s.stacks.ListByBuildRepo(ctx, owner, name)
	if err != nil {
		return false, fmt.Errorf("list stacks for repo %s/%s: %w", owner, name, err)
	}
	i := slices.IndexFunc(bases, func(b *Stack) bool { return b.ID == ruleStackID(stack) })
	if i < 0 {
		return false, nil
	}
	rule, ok := matchingRule(bases[i].BranchDeployRules, branch)
	return ok && rule.DerivesClone() == (stack.DerivedFrom != ""), nil
}

// dropUnwantedPushes ends the wait of each push, on stack or a copy of it, that no rule deploys there since the change.
func (s *Service) dropUnwantedPushes(ctx context.Context, before, stack *Stack) error {
	if reflect.DeepEqual(before.BranchDeployRules, stack.BranchDeployRules) && reflect.DeepEqual(before.BuildSource, stack.BuildSource) {
		return nil
	}
	copies, err := s.stacks.ListByDerivedFrom(ctx, stack.ID)
	if err != nil {
		return fmt.Errorf("list the copies of stack %s: %w", stack.ID, err)
	}
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	var errs []error
	for _, on := range append(copies, stack) {
		push, err := s.repo.WaitingPush(ctx, on.ID)
		if errors.Is(err, apperrs.ErrNotFound) || err == nil && push.WorkspaceArchived {
			continue
		}
		if err != nil {
			return err
		}
		wanted, err := s.stillWanted(ctx, on, push)
		if err == nil && !wanted {
			err = s.repo.DropPush(ctx, on.ID, waitingPushChanged(on))
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// deployOfWaiting is the event a deploy of ref writes beside it when that commit waited on stack: the wait ends with it.
func (s *Service) deployOfWaiting(ctx context.Context, stack *Stack, ref string) []eventbus.OutboxEvent {
	push, err := s.repo.WaitingPush(ctx, stack.ID)
	if err != nil || push.Ref != ref {
		return nil
	}
	return []eventbus.OutboxEvent{waitingPushChanged(stack)}
}

func waitingPushChanged(stack *Stack) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicWaitingPushChanged, Payload: WaitingPushChangedEvent{StackID: stack.ID, ProjectID: stack.ProjectID}}
}
