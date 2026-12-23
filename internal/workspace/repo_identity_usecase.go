package workspace

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// MatchDeliveredRepo brings the attachment of a repository the git host just named up to date before anything matches
// it by name (ADR 0330). Found by id under another owner/name, it was renamed or transferred, and every row naming it
// follows. Not found by id, it is looked up by its former owner/name (what a rename or transfer delivery says it was;
// empty means the delivered one) and, holding no id yet, takes this one, then follows the new name. The host's signed
// delivery is the authority, so no permission is asked.
func (s *Service) MatchDeliveredRepo(ctx context.Context, id int64, owner, name, formerOwner, formerName string) error {
	if id == 0 || owner == "" || name == "" {
		return nil
	}
	ref, err := s.repoWithID(ctx, owner, id)
	if errors.Is(err, apperrs.ErrNotFound) {
		ref, err = s.repo.GetRepoByFullName(ctx, cmp.Or(formerOwner, owner), cmp.Or(formerName, name))
		if errors.Is(err, apperrs.ErrNotFound) || (err == nil && ref.GitHubID != 0) {
			return nil
		}
		if err == nil {
			err = s.repo.FillRepoGitHubID(ctx, ref.Owner, ref.Name, id)
			if err != nil {
				return s.keepBoth(ctx, err, ref.FullName, owner+"/"+name)
			}
		}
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

// repoWithID looks an id up on the host owner names: two hosts number their repositories alike.
func (s *Service) repoWithID(ctx context.Context, owner string, id int64) (RepoRef, error) {
	if _, host := repohost.Split(owner); host != "" {
		return s.repo.GetRepoOnHost(ctx, host, id)
	}
	return s.repo.GetRepoByGitHubID(ctx, id)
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
