package repository

import (
	"context"
	"errors"
	"fmt"

	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// MCPTools returns the repository tools: the project wizard's first two steps, list and scan.
func MCPTools(svc *Service) []mcptool.Tool {
	return []mcptool.Tool{repositoryListTool(svc), repositoryScanTool(svc)}
}

type repositoryListIn struct {
	mcptool.PageArgs
	WorkspaceID   string `json:"workspace_id,omitempty" jsonschema:"A workspace from workspace_list where you can create projects; any of them by default."`
	Host          string `json:"host,omitempty" jsonschema:"List a git host workspace_id connected, such as git.example.com, not GitHub."`
	Hosts         bool   `json:"hosts,omitempty" jsonschema:"List the git hosts workspace_id connected, not repositories."`
	Query         string `json:"q,omitempty" jsonschema:"Only repositories whose owner/name contains this, in 3 characters or more."`
	Refresh       bool   `json:"refresh,omitempty" jsonschema:"Ask GitHub again, not the last minute's answer."`
	Installations bool   `json:"installations,omitempty" jsonschema:"Also return the accounts the App is installed on: which repositories each grants, the workspaces that use it, and where that is changed."`
}

// repositoryListOut is the page plus the installations behind it, returned only when they were asked for.
type repositoryListOut struct {
	mcptool.Page[Repo]
	Installations []Installation `json:"installations"`
}

func repositoryListTool(svc *Service) mcptool.Tool {
	return mcptool.New("repository_list", "List repositories",
		"Lists the repositories you can make a project from: those your own GitHub account can open where Nexul's "+
			"GitHub App is installed, or with host those of a connected Gitea or Forgejo. Pick one for repository_scan or "+
			"project_update's add_repositories. A missing one means "+
			"your account cannot open it or its owner lacks the App (https://github.com/apps/<app slug>/installations/new).",
		mcptool.Hints{ReadOnly: true},
		func(ctx context.Context, in repositoryListIn) (any, error) {
			if in.Hosts {
				hosts, err := svc.ConnectedHosts(ctx, in.WorkspaceID)
				if err != nil {
					return nil, err
				}
				return mcptool.Paginate(hosts, in.PageArgs), nil
			}
			repos, err := svc.ListRepos(ctx, in.WorkspaceID, in.Host, in.Query, in.Refresh)
			if err != nil {
				return nil, err
			}
			page := mcptool.Paginate(repos, in.PageArgs)
			if !in.Installations {
				return page, nil
			}
			installs, err := svc.ListInstallations(ctx)
			if err != nil {
				return nil, err
			}
			return repositoryListOut{Page: page, Installations: installs}, nil
		})
}

type repositoryScanIn struct {
	WorkspaceID string `json:"workspace_id,omitempty" jsonschema:"A workspace from workspace_list where you can create projects; any of them by default."`
	Owner       string `json:"owner" jsonschema:"The repository's owner."`
	Repo        string `json:"repo" jsonschema:"The repository's name."`
	Ref         string `json:"ref,omitempty" jsonschema:"The branch, tag, or commit. Defaults to the default branch."`
	Machine     string `json:"machine,omitempty" jsonschema:"Plans a railpack candidate on this machine, by name. Needs Deploy to on it."`
}

func repositoryScanTool(svc *Service) mcptool.Tool {
	return mcptool.New("repository_scan", "Scan repository",
		"Reads a repository's files and proposes deployable candidates: one per compose file and standalone "+
			"Dockerfile, with its services, ports, and env keys, or with neither file a railpack one, whose plan "+
			"needs machine. Pass a candidate unchanged to stack_create. Only a repository you can open scans.",
		mcptool.Hints{ReadOnly: true},
		func(ctx context.Context, in repositoryScanIn) (any, error) {
			out, err := svc.Scan(ctx, in.WorkspaceID, in.Owner, in.Repo, in.Ref, in.Machine)
			if errors.Is(err, apperrors.ErrNotFound) {
				return nil, fmt.Errorf("%w; repository_list lists the repositories Nexul can read", err)
			}
			if err != nil {
				return nil, err
			}
			return out, nil
		})
}
