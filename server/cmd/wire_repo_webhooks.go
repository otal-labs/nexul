package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/gitprovider/gitea"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/turns"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/workspace"
)

// githubWebhookSecret derives the repository webhook secret, so the auth secret that signs sessions never leaves the instance.
func githubWebhookSecret(authSecret string) string {
	return hex.EncodeToString(crypto.DeriveKey("nexul github webhook secret:" + authSecret))
}

// repoWebhooks keeps this instance's webhook registered on the repositories attached to projects.
type repoWebhooks struct {
	git         gitprovider.GitProvider
	instanceURL func(ctx context.Context) (string, error)
	secret      string
	openPRs     func(ctx context.Context, owner, name string) ([]int, error)
	bus         gitprovider.Publisher
	// repos follows a repository renamed or transferred while no delivery said so; nil skips it.
	repos gitprovider.RepoMatcher
	// attached and hostSecret are what a webhook on a connected host is addressed and signed by; nil without any.
	attached   attachedRepos
	hostSecret func(gitea.HookSource) string
	// turns has one repository's webhook made or removed at a time, so a detach meanwhile leaves none behind.
	turns *turns.Turns
}

// hostWait bounds what an attach or a detach still does at the host once whoever asked for it is gone.
const hostWait = time.Minute

func (h repoWebhooks) turn(owner, name string) (done func()) {
	return h.turns.Take(strings.ToLower(owner + "/" + name))
}

// detached reports that no project has the repository any more, as when it was detached while its host was asked something.
func (h repoWebhooks) detached(ctx context.Context, owner, name string) (bool, error) {
	if h.attached == nil {
		return false, nil
	}
	_, err := h.attached.GetRepoByFullName(ctx, owner, name)
	if errors.Is(err, apperrs.ErrNotFound) {
		return true, nil
	}
	return false, err
}

// attachedRepos reads an attachment and its project.
type attachedRepos interface {
	GetRepoByFullName(ctx context.Context, owner, name string) (workspace.RepoRef, error)
	Get(ctx context.Context, id string) (*workspace.Project, error)
}

func (h repoWebhooks) hookURL(ctx context.Context, path string) (string, error) {
	base, err := h.instanceURL(ctx)
	if err != nil {
		return "", fmt.Errorf("read instance url: %w", err)
	}
	if base == "" {
		return "", errors.New("instance url is not set yet")
	}
	return strings.TrimRight(base, "/") + path, nil
}

// ensure registers an attached repository's webhook unless this instance's is there, whose events it brings up to date;
// another instance's hook is left alone.
func (h repoWebhooks) ensure(ctx context.Context, owner, name string) error {
	defer h.turn(owner, name)()
	if gone, err := h.detached(ctx, owner, name); err != nil || gone {
		return err
	}
	want, err := h.repoHook(ctx, owner, name)
	if err != nil {
		return err
	}
	hooks, err := h.git.ListWebhooks(ctx, owner, name)
	if err != nil {
		return err
	}
	if err := h.dropFormer(ctx, owner, name, want, hooks); err != nil {
		return err
	}
	for _, hook := range hooks {
		if hook.URL != want.URL {
			continue
		}
		if !hook.Stale {
			return nil
		}
		return h.git.UpdateWebhook(ctx, owner, name, hook.ID)
	}
	_, err = h.git.CreateWebhook(ctx, owner, name, want.WebhookConfig)
	return err
}

// dropFormer deletes the webhooks an earlier attach left, which a host away at the detach kept.
func (h repoWebhooks) dropFormer(ctx context.Context, owner, name string, want hookWant, hooks []gitprovider.Webhook) error {
	for _, hook := range hooks {
		if hook.URL == want.URL || !want.ours(hook.URL) {
			continue
		}
		if err := h.git.DeleteWebhook(ctx, owner, name, hook.ID); err != nil {
			return err
		}
	}
	return nil
}

// remove deletes only this instance's webhook from the repository.
func (h repoWebhooks) remove(ctx context.Context, owner, name string) error {
	want, err := h.repoHook(ctx, owner, name)
	if err != nil {
		return err
	}
	hooks, err := h.git.ListWebhooks(ctx, owner, name)
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if !want.ours(hook.URL) {
			continue
		}
		if err := h.git.DeleteWebhook(ctx, owner, name, hook.ID); err != nil {
			return err
		}
	}
	return nil
}

// catchUp publishes the merge, close or head of every PR a ticket still links as open, for deliveries no webhook was there to receive.
func (h repoWebhooks) catchUp(ctx context.Context, owner, name string) error {
	numbers, err := h.openPRs(ctx, owner, name)
	if err != nil {
		return err
	}
	var errs []error
	for _, n := range numbers {
		pr, err := h.git.GetPR(ctx, owner, name, n)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		pr.LinkedTicketIDs = []string{}
		topic, ev := gitprovider.TopicPRClosed, any(gitprovider.PREvent{Owner: owner, Repo: name, PR: *pr})
		if pr.State != gitprovider.PRStateClosed {
			topic, ev = gitprovider.TopicPRSynchronized, gitprovider.PRSynchronizedEvent{Owner: owner, Repo: name, PR: *pr}
		}
		if pr.Merged {
			topic = gitprovider.TopicPRMerged
		}
		if err := h.bus.Publish(ctx, topic, ev); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// track registers the webhook, then catches up on what it missed; registering first leaves no gap between the two.
func (h repoWebhooks) track(ctx context.Context, owner, name string, logger *slog.Logger) {
	repo := owner + "/" + name
	if err := h.ensure(ctx, owner, name); err != nil {
		logger.Warn("repo webhooks: register failed", "repo", repo, "error", err)
	}
	if err := h.catchUp(ctx, owner, name); err != nil {
		logger.Warn("repo webhooks: pull request catch-up failed", "repo", repo, "error", err)
	}
}

// ensureAll tracks every attached repository, covering repos attached before this existed and merges missed while down.
// Each host has its own turn, so one that is away holds up its own repositories alone.
func (h repoWebhooks) ensureAll(ctx context.Context, list func(context.Context) ([]workspace.RepoRef, error), logger *slog.Logger) {
	repos, err := list(ctx)
	if err != nil {
		logger.Warn("repo webhooks: list attached repos failed", "error", err)
		return
	}
	byHost := map[string][]workspace.RepoRef{}
	for _, r := range repos {
		_, key := repohost.Split(r.Owner)
		byHost[key] = append(byHost[key], r)
	}
	var wg sync.WaitGroup
	for key, on := range byHost {
		if key == "" {
			continue
		}
		wg.Go(func() {
			defer logging.Recover(logger, "repo webhooks of "+key)
			h.ensureEach(ctx, on, logger)
		})
	}
	h.ensureEach(ctx, byHost[""], logger)
	wg.Wait()
}

func (h repoWebhooks) ensureEach(ctx context.Context, repos []workspace.RepoRef, logger *slog.Logger) {
	for _, r := range repos {
		owner, name := h.heal(ctx, r, logger)
		h.track(ctx, owner, name, logger)
	}
}

// heal asks the host what an attached repository is called now, so one renamed or transferred before its id was stored
// follows its new name (ADR 0330); the host answers an old name with the repository it became. A failed read changes nothing.
func (h repoWebhooks) heal(ctx context.Context, r workspace.RepoRef, logger *slog.Logger) (string, string) {
	if h.repos == nil || (r.ConnectorID != githubConnectorID && r.ConnectorID != repohost.Connector) {
		return r.Owner, r.Name
	}
	repo, err := h.git.GetRepo(ctx, r.Owner, r.Name)
	if err != nil {
		logger.Warn("repo webhooks: read repository failed", "repo", r.FullName, "error", err)
		return r.Owner, r.Name
	}
	if err := h.repos.MatchDeliveredRepo(ctx, repo.ID, repo.Owner, repo.Name, r.Owner, r.Name); err != nil {
		logger.Warn("repo webhooks: follow repository failed", "repo", r.FullName, "error", err)
		return r.Owner, r.Name
	}
	return repo.Owner, repo.Name
}

// repoID is the host's id of owner/name, or 0 when it can't say: the next delivery for the repository fills it then.
func (h repoWebhooks) repoID(ctx context.Context, owner, name string) int64 {
	repo, err := h.git.GetRepo(ctx, owner, name)
	if err != nil {
		logging.FromCtx(ctx).Warn("repo webhooks: read repository id failed", "repo", owner+"/"+name, "error", err)
		return 0
	}
	return repo.ID
}

// hookedProjects wraps every repo attach and detach path; a webhook or catch-up failure is logged, never fails the attach.
type hookedProjects struct {
	workspace.Repo
	hooks repoWebhooks
	scope *githubInstallationScope
}

// hostRepo is what the host says of a repository being attached from it, once the attacher and its account may.
func (p hookedProjects) hostRepo(ctx context.Context, projectID string, r workspace.RepoRef) (repository.Repo, error) {
	if p.scope == nil {
		return repository.Repo{}, fmt.Errorf("%w: git hosts are not set up on this server", apperrs.ErrInvalid)
	}
	project, err := p.scope.projects.Get(ctx, projectID)
	if err != nil {
		return repository.Repo{}, err
	}
	return p.scope.repos.HostRepo(ctx, project.WorkspaceID, r.Owner, r.Name)
}

func (p hookedProjects) AddRepo(ctx context.Context, projectID string, r workspace.RepoRef, events ...eventbus.OutboxEvent) error {
	if repohost.ConnectorOf(r.Owner) == repohost.Connector {
		found, err := p.hostRepo(ctx, projectID, r)
		if err != nil {
			return err
		}
		r.ConnectorID, r.GitHubID, r.HookVersion = repohost.Connector, found.ID, crypto.RandomHex(8)
	}
	if r.ConnectorID == githubConnectorID {
		if err := githubapp.ValidateRepository(r.Owner, r.Name); err != nil {
			return err
		}
	}
	if p.scope != nil {
		if err := p.scope.RequireAttach(ctx, projectID, r.Owner, r.Name, r.ConnectorID); err != nil {
			return err
		}
	}
	if r.ConnectorID == githubConnectorID && r.GitHubID == 0 {
		r.GitHubID = p.hooks.repoID(ctx, r.Owner, r.Name)
	}
	if err := p.Repo.AddRepo(ctx, projectID, r, events...); err != nil {
		return err
	}
	// Attached now, so it needs its webhook even when whoever attached it has closed the page.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hostWait)
	defer cancel()
	p.hooks.track(ctx, r.Owner, r.Name, logging.FromCtx(ctx))
	return nil
}

// RemoveRepo deletes the webhook first, while the attachment still resolves which connector reaches the repo.
func (p hookedProjects) RemoveRepo(ctx context.Context, owner, name string, events ...eventbus.OutboxEvent) error {
	defer p.hooks.turn(owner, name)()
	// Both or neither: one still attached without its webhook hears of no push until the server starts again.
	ctx = context.WithoutCancel(ctx)
	host, cancel := context.WithTimeout(ctx, hostWait)
	defer cancel()
	if err := p.hooks.remove(host, owner, name); err != nil {
		logging.FromCtx(ctx).Warn("repo webhooks: remove failed", "repo", owner+"/"+name, "error", err)
	}
	return p.Repo.RemoveRepo(ctx, owner, name, events...)
}
