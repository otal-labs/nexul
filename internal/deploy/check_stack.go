package deploy

import "context"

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
		existing, err := s.loadForUpdate(ctx, stack)
		if err != nil {
			return err
		}
		if err := s.checkProject(ctx, &stack); err != nil {
			return err
		}
		stack.Slug = existing.Slug
		return s.checkSlugUnique(ctx, &stack, stack.ID)
	}
	if err := s.checkProject(ctx, &stack); err != nil {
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
