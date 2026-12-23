package main

import (
	"context"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/runner"
)

// buildPlanner has a machine read a repository for repository_scan. That runs a program there, so it takes Deploy to on it, as
// building does.
type buildPlanner struct {
	access  *access.Service
	git     gitProviderRouter
	runners *runner.Handler
}

// PlanBuild implements repository.Planner; the caller has just opened the repository, on GitHub with their own token or on a
// host workspaceID connected.
func (p buildPlanner) PlanBuild(ctx context.Context, workspaceID, machine, owner, name, ref string) (*repository.BuildPlan, error) {
	if err := p.access.RequireMachineNamed(ctx, machine, permissions.MachinesDeploy); err != nil {
		return nil, err
	}
	credentials, err := p.git.unattachedClone(ctx, workspaceID, owner, name)
	if err != nil {
		return nil, err
	}
	plan, err := p.runners.PlanBuild(ctx, machine, owner+"/"+name, ref, credentials)
	if err != nil {
		return nil, err
	}
	return &repository.BuildPlan{
		Version: plan.Version, Language: plan.Language, BuildCommand: plan.BuildCommand, StartCommand: plan.StartCommand, Problem: plan.Problem,
	}, nil
}

// unattachedClone is what a runner clones owner/name with before any project has it: RepoToken asks for the project, this for a
// caller that has checked that the person asking may open the repository.
func (g gitProviderRouter) unattachedClone(ctx context.Context, workspaceID, owner, name string) (runner.CloneCredentials, error) {
	if err := repohost.Validate(owner, name); err != nil {
		return runner.CloneCredentials{}, err
	}
	if _, key := repohost.Split(owner); key != "" {
		h, err := g.hosts.connected(ctx, workspaceID, key)
		if err != nil {
			return runner.CloneCredentials{}, err
		}
		return cloneFromHost(h, owner, name), nil
	}
	app, err := g.githubApp(ctx)
	if err != nil {
		return runner.CloneCredentials{}, err
	}
	if app != nil {
		token, err := app.CloneToken(ctx, owner, name)
		return runner.CloneCredentials{Token: token}, err
	}
	credentials, err := g.signInToken(ctx, owner, name)
	if credentials.AllowFallback {
		return credentials, nil // as for a deploy: the runner clones with its own token, or a public repository with none
	}
	return credentials, err
}
