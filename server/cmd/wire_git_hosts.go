package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/githosts"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/gitprovider/gitea"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/workspace"
)

// gitHosts builds the client of a workspace's connected host, fresh per call, so a token replaced or a host disconnected
// counts from the next one (ADR 0525).
type gitHosts struct {
	hosts    githosts.Repo
	projects interface {
		Get(ctx context.Context, id string) (*workspace.Project, error)
	}
	// refuse is the outbound rule for an address a person typed (ADR 0306).
	refuse func(netip.AddrPort) string
}

// connected is workspaceID's host keyed key; a workspace never reaches one another workspace connected.
func (g *gitHosts) connected(ctx context.Context, workspaceID, key string) (*githosts.Host, error) {
	if g == nil {
		return nil, fmt.Errorf("%w: git hosts are not set up on this server", apperrs.ErrInvalid)
	}
	h, err := g.hosts.GetByKey(ctx, workspaceID, key)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, apperrs.WithCode("workspace_git_host_not_connected",
			fmt.Errorf("%w: %s is not connected to this workspace; its Owner connects it in Configuration → Git hosts", apperrs.ErrInvalid, key))
	}
	return h, err
}

func (g *gitHosts) client(h githosts.Host) (*gitea.Client, error) {
	return gitea.New(gitea.Host{Key: h.Key, Address: h.Address, Token: h.Token, CACert: h.CACert}, g.refuse)
}

// ofRepo is the host ref is on, as its project's workspace connected it.
func (g *gitHosts) ofRepo(ctx context.Context, ref workspace.RepoRef) (*githosts.Host, error) {
	_, key := repohost.Split(ref.Owner)
	if g == nil {
		return g.connected(ctx, "", key)
	}
	project, err := g.projects.Get(ctx, ref.ProjectID)
	if err != nil {
		return nil, err
	}
	return g.connected(ctx, project.WorkspaceID, key)
}

// forRepo is the client background work on an attached repository reads its host with.
func (g *gitHosts) forRepo(ctx context.Context, ref workspace.RepoRef) (gitprovider.GitProvider, error) {
	h, err := g.ofRepo(ctx, ref)
	if err != nil {
		return nil, err
	}
	return g.client(*h)
}

// clone is what a runner clones ref with: the host's own address and its build token, which these hosts cannot narrow to
// one repository through their API.
func (g *gitHosts) clone(ctx context.Context, ref workspace.RepoRef) (runner.CloneCredentials, error) {
	h, err := g.ofRepo(ctx, ref)
	if err != nil {
		return runner.CloneCredentials{}, err
	}
	return cloneFromHost(h, ref.Owner, ref.Name), nil
}

func cloneFromHost(h *githosts.Host, owner, name string) runner.CloneCredentials {
	account, _ := repohost.Split(owner)
	return runner.CloneCredentials{Token: h.BuildToken(), URL: h.Address + "/" + account + "/" + name + ".git", CACert: h.CACert}
}

// Probe implements githosts.Prober over the host's API.
func (g *gitHosts) Probe(ctx context.Context, h githosts.Host) (githosts.Identity, error) {
	c, err := g.client(h)
	if err != nil {
		return githosts.Identity{}, err
	}
	found, err := c.Check(ctx)
	if err != nil {
		return githosts.Identity{}, tokenRefused(err, "the token", "read:user, write:repository and write:issue")
	}
	if h.CloneToken != "" {
		h.Token = h.CloneToken
		if c, err = g.client(h); err != nil {
			return githosts.Identity{}, err
		}
		if err := c.CheckRead(ctx); err != nil {
			return githosts.Identity{}, tokenRefused(err, "the token for builds", "read:repository")
		}
	}
	return githosts.Identity{Kind: githosts.Kind(found.Kind), Version: found.Version, Account: found.Account}, nil
}

// tokenRefused words a refusal for the form the token was just typed in.
func tokenRefused(err error, which, permissions string) error {
	if !errors.Is(err, apperrs.ErrUnauthorized) {
		return err
	}
	return fmt.Errorf("%w: the host does not take %s, or it lacks a permission: it needs %s", apperrs.ErrInvalid, which, permissions)
}

// Connected implements repository.Hosts.
func (g *gitHosts) Connected(ctx context.Context, workspaceID string) ([]repository.ConnectedHost, error) {
	hosts, err := g.hosts.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]repository.ConnectedHost, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, repository.ConnectedHost{Host: h.Key, Kind: string(h.Kind), Address: h.Address})
	}
	return out, nil
}

// HostView implements repository.Hosts: a workspace's host as its bot account sees it.
func (g *gitHosts) HostView(ctx context.Context, workspaceID, key string) (repository.HostView, error) {
	h, err := g.connected(ctx, workspaceID, key)
	if err != nil {
		return nil, err
	}
	c, err := g.client(*h)
	if err != nil {
		return nil, err
	}
	return hostView{client: c, account: h.Account}, nil
}

type hostView struct {
	client  *gitea.Client
	account string
}

func toHostRepo(r *gitprovider.Repo) repository.Repo {
	out := toRepositoryRepo(r)
	out.Provider = repohost.Connector
	return out
}

func (v hostView) Repos(ctx context.Context) ([]repository.Repo, error) {
	repos, err := v.client.ListRepos(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]repository.Repo, 0, len(repos))
	for _, r := range repos {
		if r.Admin {
			out = append(out, toHostRepo(r))
		}
	}
	return out, nil
}

// Repo refuses one its account does not administer: without its webhook a push would silently deploy nothing.
func (v hostView) Repo(ctx context.Context, owner, name string) (repository.Repo, error) {
	r, err := v.client.GetRepo(ctx, owner, name)
	if err != nil {
		return repository.Repo{}, err
	}
	if !r.Admin {
		return repository.Repo{}, fmt.Errorf("%w: %s is no administrator of %s/%s, which adding its webhook takes; make it one on the host", apperrs.ErrForbidden, v.account, owner, name)
	}
	return toHostRepo(r), nil
}

func (v hostView) GetTree(ctx context.Context, owner, name, ref string) (string, []repository.TreeEntry, error) {
	if ref == "" {
		r, err := v.client.GetRepo(ctx, owner, name)
		if err != nil {
			return "", nil, err
		}
		if ref = r.DefaultBranch; r.Empty {
			return ref, []repository.TreeEntry{}, nil
		}
	}
	entries, err := v.client.GetTree(ctx, owner, name, ref)
	if err != nil {
		return "", nil, err
	}
	out := make([]repository.TreeEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, repository.TreeEntry{Path: e.Path, Type: e.Type})
	}
	return ref, out, nil
}

func (v hostView) GetFile(ctx context.Context, owner, name, ref, path string) ([]byte, error) {
	return v.client.GetFile(ctx, owner, name, ref, path)
}

// gitHostWebhookSecret derives the secret of one attachment's webhook, so nobody who can read it on the host can sign for
// another repository, or for this one once it is attached again.
func gitHostWebhookSecret(authSecret string) func(gitea.HookSource) string {
	return func(src gitea.HookSource) string {
		return hex.EncodeToString(crypto.DeriveKey("nexul git host webhook secret:" + src.Path() + ":" + authSecret))
	}
}

// gitHostAttachments answers the receiver and the translator for the repositories workspaces attached.
type gitHostAttachments struct {
	gitprovider.RepoMatcher
	repos *storage.ProjectsRepo
	hosts *gitHosts
}

func (a gitHostAttachments) Attached(ctx context.Context, src gitea.HookSource) (gitea.Attachment, error) {
	ref, h, err := a.onHost(ctx, src.Host, src.RepoID)
	if err != nil {
		return gitea.Attachment{}, err
	}
	if h.WorkspaceID != src.WorkspaceID || ref.HookVersion != src.Version {
		return gitea.Attachment{}, fmt.Errorf("webhook of repository %d on %s: %w", src.RepoID, src.Host, apperrs.ErrNotFound)
	}
	return gitea.Attachment{Owner: ref.Owner, Name: ref.Name}, nil
}

func (a gitHostAttachments) Open(ctx context.Context, key string, id int64) (gitea.Attachment, *gitea.Client, error) {
	ref, h, err := a.onHost(ctx, key, id)
	if err != nil {
		return gitea.Attachment{}, nil, err
	}
	c, err := a.hosts.client(*h)
	return gitea.Attachment{Owner: ref.Owner, Name: ref.Name}, c, err
}

// onHost is the attachment of a repository by its host's id, with the host as the attaching workspace connected it.
func (a gitHostAttachments) onHost(ctx context.Context, key string, id int64) (workspace.RepoRef, *githosts.Host, error) {
	ref, err := a.repos.GetRepoOnHost(ctx, key, id)
	if err != nil {
		return ref, nil, err
	}
	project, err := a.repos.Get(ctx, ref.ProjectID)
	if err != nil {
		return ref, nil, err
	}
	h, err := a.hosts.hosts.GetByKey(ctx, project.WorkspaceID, key)
	return ref, h, err
}

// gitHostWebhooks is the receiver of every connected host's deliveries, built here alone so its tests run what the route serves.
func gitHostWebhooks(authSecret string, store *storage.Store, hosts *gitHosts) http.Handler {
	return gitea.NewReceiver(gitHostWebhookSecret(authSecret), store.Outbox, gitHostAttachments{repos: store.Projects, hosts: hosts})
}

// gitHostChecks keeps a connected host's checks on the review record.
type gitHostChecks struct {
	reviews *codereview.Service
}

func (c gitHostChecks) SetHeadChecks(ctx context.Context, repo string, number int, sha string, asked time.Time, runs []gitprovider.CheckRun) error {
	kept := make([]codereview.CheckRun, 0, len(runs))
	for _, r := range runs {
		kept = append(kept, codereview.CheckRun(r))
	}
	return c.reviews.SetHeadChecks(ctx, repo, number, sha, asked, kept)
}

// hookWant is the webhook a repository's host should have, and what starts the address of any this instance gave it before.
type hookWant struct {
	gitprovider.WebhookConfig
	// former is "" for GitHub, whose one address never changes.
	former string
}

// ours reports whether address is this webhook's, now or from an earlier attach.
func (w hookWant) ours(address string) bool {
	return address == w.URL || (w.former != "" && strings.HasPrefix(address, w.former))
}

// repoHook is the webhook owner/name's host should have: GitHub's one address, or the attachment's own on a connected host.
func (h repoWebhooks) repoHook(ctx context.Context, owner, name string) (hookWant, error) {
	if repohost.ConnectorOf(owner) != repohost.Connector {
		url, err := h.hookURL(ctx, "/hooks/github")
		return hookWant{WebhookConfig: gitprovider.WebhookConfig{URL: url, Secret: h.secret}}, err
	}
	src, err := h.hookSource(ctx, owner, name)
	if err != nil {
		return hookWant{}, err
	}
	url, err := h.hookURL(ctx, src.Path())
	if err != nil {
		return hookWant{}, err
	}
	former, err := h.hookURL(ctx, src.RepoPath())
	return hookWant{WebhookConfig: gitprovider.WebhookConfig{URL: url, Secret: h.hostSecret(src)}, former: former}, err
}

// hookSource reads the attachment, whose id, version and workspace the webhook's address holds.
func (h repoWebhooks) hookSource(ctx context.Context, owner, name string) (gitea.HookSource, error) {
	if h.attached == nil {
		return gitea.HookSource{}, errors.New("git hosts are not wired")
	}
	ref, err := h.attached.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return gitea.HookSource{}, err
	}
	project, err := h.attached.Get(ctx, ref.ProjectID)
	if err != nil {
		return gitea.HookSource{}, err
	}
	_, key := repohost.Split(ref.Owner)
	return gitea.HookSource{WorkspaceID: project.WorkspaceID, Host: key, RepoID: ref.GitHubID, Version: ref.HookVersion}, nil
}
