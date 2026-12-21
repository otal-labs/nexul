package workspace

import (
	"context"
	"errors"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// MatchDeliveredRepo brings the attachment of a repository the git host just named up to date before anything matches
// it by name (ADR 0330): found by id under another owner/name, it was renamed or transferred, and every row naming it
// follows; found only by owner/name with no id yet, it takes this one. The host's signed delivery is the authority, so
// no permission is asked.
func (s *Service) MatchDeliveredRepo(ctx context.Context, id int64, owner, name string) error {
	if id == 0 || owner == "" || name == "" {
		return nil
	}
	ref, err := s.repo.GetRepoByGitHubID(ctx, id)
	if errors.Is(err, apperrs.ErrNotFound) {
		err = s.repo.FillRepoGitHubID(ctx, owner, name, id)
		return s.keepBoth(ctx, err, owner+"/"+name, owner+"/"+name)
	}
	if err != nil {
		return err
	}
	if ref.Owner == owner && ref.Name == name {
		return nil
	}
	err = s.repo.RenameRepo(ctx, ref.Owner, ref.Name, owner, name)
	return s.keepBoth(ctx, err, ref.FullName, owner+"/"+name)
}

// keepBoth lets a delivery through when its name is attached apart as well (a case twin from before attach compared
// case, or the new name attached by hand): failing every delivery would not let a person pick which one stays.
func (s *Service) keepBoth(ctx context.Context, err error, from, to string) error {
	if errors.Is(err, apperrs.ErrConflict) {
		logging.FromCtx(ctx).Warn("repository is attached twice; both kept", "from", from, "to", to)
		return nil
	}
	if err != nil {
		return fmt.Errorf("follow repository %s to %s: %w", from, to, err)
	}
	return nil
}
