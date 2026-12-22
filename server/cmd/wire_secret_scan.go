package main

import (
	"context"
	"fmt"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/workspace"
)

var _ secretscan.Diffs = secretDiffs{}

func secretScanDeps(store *storage.Store, a *access.Service, w *workspace.Service, git gitProviderRouter, desk crashTicketDesk) secretscan.Deps {
	desk.quiet = true
	return secretscan.Deps{Repo: store.SecretScans, Repos: issueRepos{workspace: w}, Diffs: secretDiffs{git: git}, Desk: secretDesk{desk}, Gate: a}
}

// secretDesk files a held secret's ticket with nobody as its developer: who rotates it is the Owner's call.
type secretDesk struct {
	crash crashTicketDesk
}

func (d secretDesk) File(ctx context.Context, projectID, title, body string) (string, error) {
	return d.crash.File(ctx, "", projectID, title, body, "")
}

// secretDiffs reads a push's changes as the router resolves the repository: the App's installation once a key is set.
type secretDiffs struct {
	git issueGit
}

func (d secretDiffs) Compare(ctx context.Context, owner, repo, base, head string) ([]secretscan.FileDiff, error) {
	p, err := d.git.resolve(ctx, owner, repo)
	if err != nil {
		return nil, err
	}
	reader, ok := p.(gitprovider.DiffReader)
	if !ok {
		return nil, fmt.Errorf("%w: %s/%s's git host cannot compare commits", apperrs.ErrInvalid, owner, repo)
	}
	diffs, err := reader.Compare(ctx, owner, repo, base, head)
	if err != nil {
		return nil, err
	}
	out := make([]secretscan.FileDiff, 0, len(diffs))
	for _, f := range diffs {
		out = append(out, secretscan.FileDiff{Path: f.Path, Patch: f.Patch})
	}
	return out, nil
}
