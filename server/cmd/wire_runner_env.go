package main

import (
	"context"
	"errors"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/runner"
)

var _ runner.NameLookup = runnerEnvLookupAdapter{}

// runnerEnvLookupAdapter adapts deploy to runner's EnvLookup seam: deploy.requested carries only redacted env keys.
type runnerEnvLookupAdapter struct {
	deploy *deploy.Service
}

func (a runnerEnvLookupAdapter) ResolveEnv(ctx context.Context, deployID string) (map[string]string, error) {
	return a.deploy.EnvOf(ctx, deployID)
}

// ContainerEnv is what a deploy's containers get beside the stack's env and a build never sees: the stack's own Nexul
// token, minted as the job goes out (ADR 0520).
func (a runnerEnvLookupAdapter) ContainerEnv(ctx context.Context, deployID string) (map[string]string, error) {
	return a.deploy.MintCredential(ctx, deployID)
}

func (a runnerEnvLookupAdapter) NameHolder(ctx context.Context, machine, slug string) (*runner.NameHolder, error) {
	h, err := a.deploy.HolderOf(ctx, slug, machine)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &runner.NameHolder{Strategy: string(h.Stack.Strategy), LastDeploy: h.LastDeploy, Deployed: h.Deployed, Containers: h.Containers}, nil
}
