package deploy

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ListStacksWithServices is ListStacks with each stack's containers by its id, in one read more however many there are.
func (s *Service) ListStacksWithServices(ctx context.Context, projectID string) ([]*Stack, map[string][]*Container, error) {
	stacks, err := s.ListStacks(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	stackIDs := make([]string, len(stacks))
	for i, st := range stacks {
		stackIDs[i] = st.ID
	}
	rows, err := s.services.ListByStacks(ctx, stackIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("list services of project %s: %w", projectID, err)
	}
	byStack := make(map[string][]*Container, len(stacks))
	for _, c := range rows {
		byStack[c.StackID] = append(byStack[c.StackID], c)
	}
	return stacks, byStack, nil
}

// CompleteStack writes the pending services a stack cut short in its create lacks, so a hostname has one to go to. A
// stack that was deployed has the ones that run.
func (s *Service) CompleteStack(ctx context.Context, id string, declared map[string]Declared) error {
	stack, err := s.loadStack(ctx, id, permissions.StacksWrite)
	if err != nil {
		return err
	}
	deploys, err := s.repo.ListRecentByStackID(ctx, id, 1)
	if err != nil || len(deploys) > 0 {
		return err
	}
	have, err := s.services.ListByStack(ctx, id)
	if err != nil {
		return fmt.Errorf("list services of stack %s: %w", id, err)
	}
	for _, svc := range declaredServices(stack, declared) {
		if slices.ContainsFunc(have, func(c *Container) bool { return c.Name == svc.Name }) {
			continue
		}
		if err := s.services.Create(ctx, &svc); err != nil {
			return fmt.Errorf("create service %s for stack %s: %w", svc.Name, stack.Name, err)
		}
	}
	return nil
}

// CheckStack answers what CreateStack, or UpdateStack for one with an id, would refuse the caller's stack for. It writes
// nothing, so a plan can say what an apply will not do; the write asks everything again itself.
func (s *Service) CheckStack(ctx context.Context, stack Stack) error {
	stack = applyStackDefaults(stack)
	if err := stack.Validate(); err != nil {
		return err
	}
	if err := s.checkBranchDeployRules(ctx, &stack); err != nil {
		return err
	}
	if stack.ID != "" {
		existing, err := s.loadForUpdate(ctx, &stack)
		if err != nil {
			return err
		}
		if err := cmp.Or(limits.Name("a stack's name", stack.Name, existing.Name), s.checkProject(ctx, &stack)); err != nil {
			return err
		}
		stack.Slug = existing.Slug
		return s.checkSlugUnique(ctx, &stack, stack.ID)
	}
	if err := cmp.Or(limits.Name("a stack's name", stack.Name, ""), s.checkProject(ctx, &stack)); err != nil {
		return err
	}
	if err := s.requireCreate(ctx, stack); err != nil {
		return err
	}
	if err := s.requireAim(ctx, stack.ProjectID, stack.Machine); err != nil {
		return err
	}
	stack.Slug = Slug(stack.Name, dnsLabelMaxLen)
	return s.checkSlugUnique(ctx, &stack, "")
}
