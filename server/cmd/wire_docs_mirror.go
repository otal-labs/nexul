package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// docsMirrorTargets adapts projects, members and access to the docs mirror's MirrorTargets seam (ADR 0301).
type docsMirrorTargets struct {
	checks   runbookChecks
	projects *storage.ProjectsRepo
	members  memberLister
}

func (t docsMirrorTargets) Repositories(ctx context.Context, projectID string) ([]string, error) {
	refs, err := t.projects.ListRepos(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list repositories of project %s: %w", projectID, err)
	}
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		// The mirror pushes as the GitHub App, so a repository on another host is no choice for it.
		if _, host := repohost.Split(r.Owner); host == "" {
			out = append(out, r.Owner+"/"+r.Name)
		}
	}
	return out, nil
}

// DocReaders fails closed past maxTicketReaderChecks members, as the retrospective's reader check does (ADR 0271).
func (t docsMirrorTargets) DocReaders(ctx context.Context, projectID string) ([]string, error) {
	ctx = access.WithMemo(ctx, t.checks.NewMemo())
	project, err := t.projects.Get(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("get project %s: %w", projectID, err)
	}
	userIDs, err := t.members.ListMemberUserIDs(ctx, project.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members of workspace %s: %w", project.WorkspaceID, err)
	}
	if len(userIDs) > maxTicketReaderChecks {
		return nil, fmt.Errorf("%w: over %d members, too many to check who reads each doc", apperrs.ErrInvalid, maxTicketReaderChecks)
	}
	var readers []string
	for _, u := range userIDs {
		ok, err := t.checks.InProject(ctx, u, projectID, permissions.DocsRead)
		if err != nil {
			return nil, fmt.Errorf("check who reads docs in project %s: %w", projectID, err)
		}
		if ok {
			readers = append(readers, u)
		}
	}
	return readers, nil
}

// docsMirrorRemote pushes to GitHub with a token for that repository alone; NEXUL_DOCS_MIRROR_REMOTE_DIR, for
// development only, points every repository at a local bare repository <dir>/<owner>/<name>.git instead.
func docsMirrorRemote(git gitProviderRouter) func(ctx context.Context, repository string) (string, string, error) {
	local := os.Getenv("NEXUL_DOCS_MIRROR_REMOTE_DIR")
	if local != "" {
		slog.Default().Warn("NEXUL_DOCS_MIRROR_REMOTE_DIR is set: the docs mirror pushes to local repositories instead of the git host; development only", "dir", local)
	}
	return func(ctx context.Context, repository string) (string, string, error) {
		owner, name, ok := strings.Cut(repository, "/")
		if !ok {
			return "", "", fmt.Errorf("%w: repository must be owner/name", apperrs.ErrInvalid)
		}
		if local != "" {
			return filepath.Join(local, owner, name+".git"), "", nil
		}
		if _, key := repohost.Split(owner); key != "" {
			return "", "", fmt.Errorf("%w: docs mirror to a GitHub repository only, and this one is on %s", apperrs.ErrInvalid, key)
		}
		app, err := git.cloneScope(ctx, owner, name)
		if err != nil {
			return "", "", err
		}
		if app == nil {
			return "", "", fmt.Errorf("%w: connect the GitHub App to push docs", apperrs.ErrInvalid)
		}
		token, err := app.PushToken(ctx, owner, name)
		if err != nil {
			return "", "", err
		}
		return "https://github.com/" + owner + "/" + name + ".git", token, nil
	}
}

var _ docs.MirrorTargets = docsMirrorTargets{}
