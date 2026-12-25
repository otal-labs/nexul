package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/gitprovider/github"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// ticketLinker adapts tickets.PRRef to gitprovider.PRRef; identical types, kept decoupled so tickets and gitprovider stay independent.
type ticketLinker struct {
	svc *tickets.Service
}

func (l ticketLinker) LinkPR(ctx context.Context, ticketID string, ref gitprovider.PRRef) error {
	return l.svc.LinkPR(ctx, ticketID, tickets.PRRef{Owner: ref.Owner, Repo: ref.Repo, Number: ref.Number, Title: ref.Title, SHA: ref.SHA})
}

func (l ticketLinker) LinkBranch(ctx context.Context, ticketID, owner, repo, branch string) error {
	return l.svc.LinkBranch(ctx, ticketID, owner, repo, branch)
}

// prTicketResolver resolves the keys a PR names within its repository's workspace (ADR 0089); a key naming no
// ticket there, or more than one, links nothing rather than a guess, and one merged into another names the ticket kept.
type prTicketResolver struct {
	repoWorkspace interface {
		OfRepo(ctx context.Context, owner, name string) (string, error)
	}
	tickets *tickets.Service
	merges  tickets.MergeReader
}

func (r prTicketResolver) TicketIDs(ctx context.Context, owner, repo string, keys []string) ([]string, error) {
	workspaceID, err := r.repoWorkspace.OfRepo(ctx, owner, repo)
	if err != nil || workspaceID == "" {
		return nil, err
	}
	var ids []string
	for _, key := range keys {
		t, err := r.tickets.Resolve(ctx, workspaceID, key)
		if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrConflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		id, err := tickets.Survivor(ctx, r.merges, t.ID)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// projectRepoLookup answers whether a repository is one of a project's, for a token held to projects (ADR 0249).
type projectRepoLookup struct {
	projects *storage.ProjectsRepo
}

func (l projectRepoLookup) HasRepo(ctx context.Context, projectID, owner, repo string) (bool, error) {
	repos, err := l.projects.ListRepos(ctx, projectID)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(repos, func(r workspace.RepoRef) bool {
		return strings.EqualFold(r.Owner, owner) && strings.EqualFold(r.Name, repo)
	}), nil
}

// ticketPRStates reads a pull request's merged, closed or open state for a ticket link made after the webhook fired.
type ticketPRStates struct {
	git gitprovider.GitProvider
}

// PRState asks no connected host for an event's link, since GitHub's wait behind it. Such a host's queue brings its merge
// after its opening, and that event links the tickets merged by itself.
func (s ticketPRStates) PRState(ctx context.Context, owner, repo string, number int) (tickets.PRState, string, error) {
	if identity.Internal(ctx) && repohost.ConnectorOf(owner) == repohost.Connector {
		return tickets.PRStateOpen, "", nil
	}
	pr, err := s.git.GetPR(ctx, owner, repo, number)
	if err != nil {
		return "", "", err
	}
	if pr.Merged {
		return tickets.PRStateMerged, pr.HeadSHA, nil
	}
	if pr.State == gitprovider.PRStateClosed {
		return tickets.PRStateClosed, pr.HeadSHA, nil
	}
	return tickets.PRStateOpen, pr.HeadSHA, nil
}

// reviewHeads asks a repository's host where a pull request is, for its review record (ADR 0017).
type reviewHeads struct{ git gitprovider.GitProvider }

func (h reviewHeads) Head(ctx context.Context, repo string, number int) (string, error) {
	owner, name, _ := strings.Cut(repo, "/")
	pr, err := h.git.GetPR(ctx, owner, name, number)
	if err != nil {
		return "", err
	}
	return pr.HeadSHA, nil
}

// ticketPRHost reads and comments on a ticket's pull request through Nexul's own git connection (ADR 0220).
type ticketPRHost struct {
	git  gitprovider.GitProvider
	gate gitprovider.Gate
}

func (h ticketPRHost) RequireRepo(ctx context.Context, owner, repo string) error {
	return h.gate.RequireRepo(ctx, owner, repo, permissions.ReposRead)
}

func (h ticketPRHost) PR(ctx context.Context, owner, repo string, number int) (tickets.PRHead, error) {
	pr, err := h.git.GetPR(ctx, owner, repo, number)
	if err != nil {
		return tickets.PRHead{}, err
	}
	return prHead(owner, repo, pr), nil
}

func prHead(owner, repo string, pr *gitprovider.PR) tickets.PRHead {
	return tickets.PRHead{Owner: owner, Repo: repo, Number: pr.Number, Base: pr.BaseBranch, Head: pr.HeadSHA, Branch: pr.HeadBranch, Open: pr.State == gitprovider.PRStateOpen && !pr.Merged, Fork: pr.Fork}
}

func (h ticketPRHost) OpenPRs(ctx context.Context, owner, repo string) ([]tickets.PRHead, error) {
	prs, err := h.git.ListPRs(ctx, owner, repo, gitprovider.PROpts{State: "open", Limit: 100})
	if err != nil {
		return nil, err
	}
	out := make([]tickets.PRHead, 0, len(prs))
	for _, pr := range prs {
		out = append(out, prHead(owner, repo, pr))
	}
	return out, nil
}

// SetOpen goes through the issue a pull request is on its host: closing one there closes it unmerged.
func (h ticketPRHost) SetOpen(ctx context.Context, owner, repo string, number int, open bool) error {
	state := "closed"
	if open {
		state = "open"
	}
	_, err := h.git.UpdateIssue(ctx, owner, repo, number, gitprovider.IssuePatch{State: &state})
	return err
}

func (h ticketPRHost) Comment(ctx context.Context, owner, repo string, number int, body string) (string, error) {
	c, err := h.git.CreateIssueComment(ctx, owner, repo, number, body)
	if err != nil {
		return "", err
	}
	return c.HTMLURL, nil
}

// gitProviderRouter resolves, per repo, which connector backs it; built fresh per call except the App's cached tokens.
type gitProviderRouter struct {
	workspace  gitRepoResolver
	connectors gitTokenResolver
	appConfigs connectors.AppConfigStore
	// apps is nil in tests that never read GitHub as the App.
	apps  *github.AppCache
	scope *githubInstallationScope
	// hosts reads the repositories on hosts workspaces connected, an owner such as acme@git.example.com.
	hosts *gitHosts
}

// gitRepoResolver is the slice of workspace.Service the router needs (ADR 0017), narrow enough to fake in tests.
type gitRepoResolver interface {
	GetRepoByFullName(ctx context.Context, owner, name string) (workspace.RepoRef, error)
}

// gitTokenResolver is the slice of connectors.Service the router needs (ADR 0017).
type gitTokenResolver interface {
	AccessToken(ctx context.Context, connectorID string) (string, error)
}

// githubApp is the App Nexul reads GitHub as once its private key is set (ADR 0144), else nil.
func (g gitProviderRouter) githubApp(ctx context.Context) (*github.App, error) {
	if g.apps == nil {
		return nil, nil
	}
	cfg, err := g.appConfigs.GetAppConfig(ctx, githubConnectorID)
	if err != nil {
		return nil, fmt.Errorf("github app config: %w", err)
	}
	if cfg.PrivateKey == "" {
		return nil, nil
	}
	return g.apps.Get(cfg.ClientID, cfg.PrivateKey, cfg.BaseURL)
}

// githubForRepo reads owner/name, linked or not, as the App's installation once a key is set, else as the connector.
func (g gitProviderRouter) githubForRepo(ctx context.Context, owner, name string) (gitprovider.GitProvider, error) {
	if err := githubapp.ValidateRepository(owner, name); err != nil {
		return nil, err
	}
	app, err := g.githubApp(ctx)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return g.resolveConnector(ctx, githubConnectorID)
	}
	return app.ForRepo(ctx, owner, name)
}

// RepoToken is the token a runner clones fullName ("owner/name") with: once a key is set, one minted for that
// repository alone with contents:read, and only while its installation is assigned to the project's workspace.
func (g gitProviderRouter) RepoToken(ctx context.Context, fullName string) (runner.CloneCredentials, error) {
	owner, name, ok := strings.Cut(fullName, "/")
	if !ok {
		return runner.CloneCredentials{}, fmt.Errorf("%w: repository must be owner/name", apperrs.ErrInvalid)
	}
	if _, key := repohost.Split(owner); key != "" {
		ref, err := g.attached(ctx, owner, name)
		if err != nil {
			return runner.CloneCredentials{}, err
		}
		return g.hosts.clone(ctx, ref)
	}
	app, err := g.cloneScope(ctx, owner, name)
	if err != nil {
		return runner.CloneCredentials{}, err
	}
	if app == nil {
		return g.signInToken(ctx, owner, name)
	}
	token, err := app.CloneToken(ctx, owner, name)
	return runner.CloneCredentials{Token: token}, err
}

// signInToken is the clone token before a key is set: the connected account's own sign-in, except one that carries
// Administration, which never leaves the server (ADR 0495). That one is traded for a token of this repository alone, and
// when GitHub won't, or won't say what it carries, there is none.
func (g gitProviderRouter) signInToken(ctx context.Context, owner, name string) (runner.CloneCredentials, error) {
	token, err := g.connectors.AccessToken(ctx, githubConnectorID)
	signIn := runner.CloneCredentials{Token: token, AllowFallback: true}
	if err != nil || token == "" {
		return signIn, err
	}
	client, err := githubClientFor(ctx, g.appConfigs, token)
	if err != nil {
		return runner.CloneCredentials{}, err
	}
	wide, err := client.HoldsAdministration(ctx)
	var refused *apperrs.RefusedElsewhereError
	if errors.As(err, &refused) && refused.Expired {
		return runner.CloneCredentials{}, fmt.Errorf("%w: GitHub no longer takes the connected account's sign-in; connect GitHub again in Settings → Connectors: %v", apperrs.ErrForbidden, err)
	}
	if err != nil {
		return runner.CloneCredentials{}, cloneNeedsKey("GitHub won't say whether the connected account's sign-in may delete repositories", err)
	}
	if !wide {
		return signIn, nil
	}
	cfg, err := g.appConfigs.GetAppConfig(ctx, githubConnectorID)
	if err != nil {
		return runner.CloneCredentials{}, fmt.Errorf("github app config: %w", err)
	}
	opts, err := githubOptions(cfg)
	if err != nil {
		return runner.CloneCredentials{}, err
	}
	scoped, err := github.ScopedToken(ctx, cfg.ClientID, cfg.ClientSecret, token, owner, name, opts...)
	if err != nil {
		return runner.CloneCredentials{}, cloneNeedsKey("the connected account's sign-in may delete repositories, and GitHub gave no narrower one", err)
	}
	return runner.CloneCredentials{Token: scoped, AllowFallback: true}, nil
}

// cloneNeedsKey says what ends a refused clone for good; an outage stays one, so the build waits and asks again.
func cloneNeedsKey(why string, err error) error {
	if errors.Is(err, apperrs.ErrRetryable) {
		return err
	}
	return fmt.Errorf("%w: %s, so no machine is given it; add the App's private key in Settings → Connectors → GitHub App: %v", apperrs.ErrForbidden, why, err)
}

// attached is the attachment of owner/name, whichever host it is on.
func (g gitProviderRouter) attached(ctx context.Context, owner, name string) (workspace.RepoRef, error) {
	if err := repohost.Validate(owner, name); err != nil {
		return workspace.RepoRef{}, err
	}
	ref, err := g.workspace.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return ref, fmt.Errorf("resolve git provider for %s/%s: %w", owner, name, err)
	}
	return ref, nil
}

// mayClone is RepoToken's check without a token, for either kind of host.
func (g gitProviderRouter) mayClone(ctx context.Context, owner, name string) error {
	if _, key := repohost.Split(owner); key == "" {
		_, err := g.cloneScope(ctx, owner, name)
		return err
	}
	ref, err := g.attached(ctx, owner, name)
	if err != nil {
		return err
	}
	_, err = g.hosts.ofRepo(ctx, ref)
	return err
}

// cloneScope is RepoToken's check without the token: the App when it reads GitHub and owner/name is linked to a
// project whose workspace is assigned its installation, nil before a key is set.
func (g gitProviderRouter) cloneScope(ctx context.Context, owner, name string) (*github.App, error) {
	if err := githubapp.ValidateRepository(owner, name); err != nil {
		return nil, err
	}
	app, err := g.githubApp(ctx)
	if err != nil || app == nil {
		return nil, err
	}
	ref, err := g.workspace.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return nil, fmt.Errorf("resolve git provider for %s/%s: %w", owner, name, err)
	}
	if ref.ConnectorID != githubConnectorID {
		return nil, fmt.Errorf("%w: %s/%s is not a GitHub repository", apperrs.ErrInvalid, owner, name)
	}
	if g.scope != nil {
		if err := g.scope.Require(ctx, ref.ProjectID, owner, name, ref.ConnectorID); err != nil {
			return nil, err
		}
	}
	return app, nil
}

// resolve builds a fresh GitProvider for owner/name's linked connector; failures are scoped to this call only.
func (g gitProviderRouter) resolve(ctx context.Context, owner, name string) (gitprovider.GitProvider, error) {
	ref, err := g.attached(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	if _, key := repohost.Split(ref.Owner); key != "" {
		return g.hosts.forRepo(ctx, ref)
	}
	if g.scope != nil {
		if err := g.scope.Require(ctx, ref.ProjectID, owner, name, ref.ConnectorID); err != nil {
			return nil, err
		}
	}
	if ref.ConnectorID == githubConnectorID {
		p, err := g.githubForRepo(ctx, owner, name)
		if err != nil {
			return nil, fmt.Errorf("resolve git provider for %s/%s: %w", owner, name, err)
		}
		return p, nil
	}
	p, err := g.resolveConnector(ctx, ref.ConnectorID)
	if err != nil {
		return nil, fmt.Errorf("resolve git provider for %s/%s: %w", owner, name, err)
	}
	return p, nil
}

// resolveConnector builds a fresh GitProvider for connectorID directly, skipping the per-repo workspace lookup.
func (g gitProviderRouter) resolveConnector(ctx context.Context, connectorID string) (gitprovider.GitProvider, error) {
	token, err := g.connectors.AccessToken(ctx, connectorID)
	if errors.Is(err, apperrs.ErrNotFound) {
		// Nobody connected it yet, which an app says in its own words by this code.
		return nil, apperrs.WithCode("git_host_not_connected", fmt.Errorf("connector %s is not connected: %w", connectorID, err))
	}
	if err != nil {
		return nil, fmt.Errorf("connector %s has no live token: %w", connectorID, err)
	}
	appCfg, err := g.appConfigs.GetAppConfig(ctx, connectorID)
	if err != nil {
		return nil, fmt.Errorf("connector %s app config: %w", connectorID, err)
	}
	switch connectorID {
	case "github":
		var opts []github.Option
		if appCfg.BaseURL != "" {
			u, err := url.Parse(appCfg.BaseURL)
			if err != nil {
				return nil, fmt.Errorf("parse connector %s base url: %w", connectorID, err)
			}
			opts = append(opts, github.WithBaseURL(u))
		}
		return github.New(token, opts...), nil
	default:
		return nil, fmt.Errorf("%w: connector %q has no git provider implementation", apperrs.ErrInvalid, connectorID)
	}
}

func (g gitProviderRouter) GetRepo(ctx context.Context, owner, name string) (*gitprovider.Repo, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.GetRepo(ctx, owner, name)
}

func (g gitProviderRouter) ListPRs(ctx context.Context, owner, name string, opts gitprovider.PROpts) ([]*gitprovider.PR, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.ListPRs(ctx, owner, name, opts)
}

func (g gitProviderRouter) GetPR(ctx context.Context, owner, name string, number int) (*gitprovider.PR, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.GetPR(ctx, owner, name, number)
}

// PRFiles implements gitprovider.PRFilesReader where the repository's git host does.
func (g gitProviderRouter) PRFiles(ctx context.Context, owner, name string, number int) ([]gitprovider.PRFile, bool, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, false, err
	}
	reader, ok := p.(gitprovider.PRFilesReader)
	if !ok {
		return nil, false, fmt.Errorf("%w: %s/%s's git host cannot show a pull request's diff", apperrs.ErrInvalid, owner, name)
	}
	return reader.PRFiles(ctx, owner, name, number)
}

func (g gitProviderRouter) PRsForCommit(ctx context.Context, owner, name, sha string) ([]*gitprovider.PR, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.PRsForCommit(ctx, owner, name, sha)
}

func (g gitProviderRouter) MergedInto(ctx context.Context, owner, name string, number int, sha string) (bool, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return false, err
	}
	return p.MergedInto(ctx, owner, name, number, sha)
}

func (g gitProviderRouter) CreateWebhook(ctx context.Context, owner, name string, cfg gitprovider.WebhookConfig) (string, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return "", err
	}
	return p.CreateWebhook(ctx, owner, name, cfg)
}

func (g gitProviderRouter) ListWebhooks(ctx context.Context, owner, name string) ([]gitprovider.Webhook, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.ListWebhooks(ctx, owner, name)
}

func (g gitProviderRouter) DeleteWebhook(ctx context.Context, owner, name, hookID string) error {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return err
	}
	return p.DeleteWebhook(ctx, owner, name, hookID)
}

func (g gitProviderRouter) GetTree(ctx context.Context, owner, name, ref string) ([]gitprovider.TreeEntry, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.GetTree(ctx, owner, name, ref)
}

func (g gitProviderRouter) GetFile(ctx context.Context, owner, name, ref, path string) ([]byte, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.GetFile(ctx, owner, name, ref, path)
}

func (g gitProviderRouter) UpdateWebhook(ctx context.Context, owner, name, hookID string) error {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return err
	}
	return p.UpdateWebhook(ctx, owner, name, hookID)
}

func (g gitProviderRouter) ListIssues(ctx context.Context, owner, name string, opts gitprovider.IssueOpts) ([]*gitprovider.Issue, int, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, 0, err
	}
	return p.ListIssues(ctx, owner, name, opts)
}

func (g gitProviderRouter) GetIssue(ctx context.Context, owner, name string, number int) (*gitprovider.Issue, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.GetIssue(ctx, owner, name, number)
}

func (g gitProviderRouter) CreateIssue(ctx context.Context, owner, name string, in gitprovider.IssueInput) (*gitprovider.Issue, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.CreateIssue(ctx, owner, name, in)
}

func (g gitProviderRouter) UpdateIssue(ctx context.Context, owner, name string, number int, patch gitprovider.IssuePatch) (*gitprovider.Issue, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.UpdateIssue(ctx, owner, name, number, patch)
}

func (g gitProviderRouter) ListIssueComments(ctx context.Context, owner, name string, number int, since time.Time) ([]*gitprovider.IssueComment, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.ListIssueComments(ctx, owner, name, number, since)
}

func (g gitProviderRouter) CreateIssueComment(ctx context.Context, owner, name string, number int, body string) (*gitprovider.IssueComment, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.CreateIssueComment(ctx, owner, name, number, body)
}

func (g gitProviderRouter) UpdateIssueComment(ctx context.Context, owner, name string, commentID int64, body string) (*gitprovider.IssueComment, error) {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	return p.UpdateIssueComment(ctx, owner, name, commentID, body)
}

func (g gitProviderRouter) DeleteIssueComment(ctx context.Context, owner, name string, commentID int64) error {
	p, err := g.resolve(ctx, owner, name)
	if err != nil {
		return err
	}
	return p.DeleteIssueComment(ctx, owner, name, commentID)
}
