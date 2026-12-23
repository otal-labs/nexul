package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/newservice"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/workspace"
)

func newServiceDeps(store *storage.Store, a *access.Service, w *workspace.Service, repos *repository.Service, people githubPeople, git gitProviderRouter, d *deploy.Service, n *dns.Service) newservice.Deps {
	gh := newServiceGitHub{repos: repos, people: people, git: git}
	return newservice.Deps{
		Repo: store.NewServices, GitHub: gh, Gate: a,
		Builds:      newServiceBuilds{github: gh, projects: w, syncedStacks: syncedStacks{deploy: d, dns: n, access: a}},
		WorkspaceOf: deployProjectStore{projects: store.Projects}.WorkspaceOf,
	}
}

// newServiceGitHub answers a new service's questions with the caller's own GitHub sign-in (ADR 0147).
type newServiceGitHub struct {
	repos  *repository.Service
	people githubPeople
	git    gitProviderRouter
}

func (g newServiceGitHub) view(ctx context.Context) (personView, error) {
	a, _ := identity.ActorFromCtx(ctx)
	return g.people.personView(ctx, a.ID)
}

// Accounts keeps the installations the caller sees to the ones a project of the workspace has a repository of. The App
// itself is asked only when an account lacks the permission.
func (g newServiceGitHub) Accounts(ctx context.Context, workspaceID string) ([]newservice.Account, error) {
	installs, err := g.repos.ListInstallations(ctx)
	if err != nil {
		return nil, err
	}
	installs = slices.DeleteFunc(installs, func(i repository.Installation) bool {
		return !slices.ContainsFunc(i.Workspaces, func(w repository.InstallationWorkspace) bool { return w.ID == workspaceID })
	})
	out := make([]newservice.Account, 0, len(installs))
	if len(installs) == 0 {
		return out, nil
	}
	app, err := g.git.githubApp(ctx)
	if err != nil {
		return nil, err
	}
	asks, settingsURL := true, ""
	if app != nil && slices.ContainsFunc(installs, func(i repository.Installation) bool { return !i.MayCreateRepos }) {
		if asks, settingsURL, err = app.AsksToCreate(ctx); err != nil {
			return nil, refusedApp(err)
		}
	}
	for _, i := range installs {
		acc := newservice.Account{Login: i.AccountLogin, Type: i.AccountType, AvatarURL: i.AccountAvatarURL, Access: newservice.AccessReady}
		switch {
		case app == nil:
			acc.Access = newservice.AccessKey
		case !i.MayCreateRepos && !asks:
			acc.Access, acc.URL = newservice.AccessApp, settingsURL
		case !i.MayCreateRepos:
			acc.Access, acc.URL = newservice.AccessAccount, i.HTMLURL
		}
		if i.RepositorySelection == "selected" {
			acc.ManageURL = i.HTMLURL
		}
		out = append(out, acc)
	}
	return out, nil
}

func (g newServiceGitHub) Source(ctx context.Context, workspaceID, owner, name string) (newservice.Source, error) {
	scan, err := g.repos.Scan(ctx, workspaceID, owner, name, "", "")
	if err != nil {
		return newservice.Source{}, err
	}
	v, err := g.view(ctx)
	if err != nil {
		return newservice.Source{}, err
	}
	repo, err := v.client.GetRepo(ctx, owner, name)
	if err != nil {
		return newservice.Source{}, refusedPerson(err)
	}
	src := newservice.Source{IsTemplate: repo.IsTemplate, Branch: scan.DefaultBranch, Env: scan.EnvKeys}
	for _, c := range scan.Candidates {
		// This form starts from a file of the template's; the project wizard is where a build without one is set up.
		if c.Kind == repository.KindRailpack {
			continue
		}
		out := newservice.Candidate{Kind: string(c.Kind), Path: c.Path}
		for _, svc := range c.Services {
			out.Services = append(out.Services, newservice.CandidateService{Name: svc.Name, Ports: slices.Concat(svc.Ports, svc.Expose)})
		}
		src.Candidates = append(src.Candidates, out)
	}
	return src, nil
}

func (g newServiceGitHub) Origin(ctx context.Context, owner, name string) (newservice.Origin, error) {
	v, err := g.view(ctx)
	if err != nil {
		return newservice.Origin{}, err
	}
	o, err := v.client.RepoOrigin(ctx, owner, name)
	if err != nil {
		return newservice.Origin{}, refusedPerson(err)
	}
	return newservice.Origin{FullName: o.FullName, From: o.From, CreatedAt: o.CreatedAt}, nil
}

func (g newServiceGitHub) Create(ctx context.Context, a newservice.Answers) error {
	v, err := g.view(ctx)
	if err != nil {
		return err
	}
	owner, name, _ := strings.Cut(a.Template, "/")
	_, err = v.client.CreateFromTemplate(ctx, gitprovider.FromTemplate{TemplateOwner: owner, TemplateName: name, Owner: a.Owner, Name: a.Name, Private: !a.Public})
	var refused *apperrs.RefusedElsewhereError
	if errors.As(err, &refused) {
		return fmt.Errorf("%w: GitHub wouldn't let you make %s/%s: %s", apperrs.ErrForbidden, a.Owner, a.Name, refused.Reason)
	}
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w: GitHub wouldn't make %s/%s: your account can't use %s as a template, or can't make repositories in %s", apperrs.ErrConflict, a.Owner, a.Name, a.Template, a.Owner)
	}
	return err
}

// Filled reads as not yet for a repository GitHub does not show at all, which a new one is for a moment.
func (g newServiceGitHub) Filled(ctx context.Context, owner, name string) (bool, error) {
	v, err := g.view(ctx)
	if err != nil {
		return false, err
	}
	_, tree, err := v.GetTree(ctx, owner, name, "")
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return false, refusedPerson(err)
	}
	return len(tree) > 0, nil
}

// newServiceBuilds makes a new service's parts through the use-cases a person's own click takes.
type newServiceBuilds struct {
	syncedStacks
	github   newServiceGitHub
	projects *workspace.Service
}

func (b newServiceBuilds) Attach(ctx context.Context, projectID, owner, name string) error {
	return b.projects.AddRepo(ctx, projectID, owner, name, githubConnectorID, workspace.RepoRoleApp)
}

// stackFor is the stack an ask describes; a Dockerfile's container gets the network the project wizard gives it.
func stackFor(projectID string, ask newservice.StackAsk) deploy.Stack {
	st := deploy.Stack{ProjectID: projectID, Name: ask.Name, Machine: ask.Machine, Strategy: deploy.StrategyCompose, ComposePath: ask.Path}
	if ask.Repo != "" {
		st.BuildSource = &deploy.BuildSource{RepoOwner: ask.Owner, RepoName: ask.Repo, Branch: ask.Branch, ComposePath: ask.Path}
	}
	if ask.Kind == string(repository.KindCompose) {
		return st
	}
	st.Strategy, st.ComposePath, st.DockerNetwork = deploy.StrategyRun, "", deploy.Slug(ask.Name, 63)+"_default"
	if st.BuildSource != nil {
		st.BuildSource.ComposePath, st.BuildSource.Dockerfile = "", ask.Path
	}
	return st
}

func (b newServiceBuilds) CheckStack(ctx context.Context, projectID string, ask newservice.StackAsk) error {
	return b.deploy.CheckStack(ctx, stackFor(projectID, ask))
}

func (b newServiceBuilds) MakeStack(ctx context.Context, projectID string, ask newservice.StackAsk) (string, error) {
	st := stackFor(projectID, ask)
	held, err := b.deploy.ListStacks(ctx, projectID)
	if err != nil {
		return "", err
	}
	made := slices.IndexFunc(held, func(h *deploy.Stack) bool {
		return h.Name == st.Name && h.Machine == st.Machine && h.BuildSource != nil &&
			strings.EqualFold(h.BuildSource.RepoOwner+"/"+h.BuildSource.RepoName, ask.Owner+"/"+ask.Repo)
	})
	// Someone who has since pointed it at another file means that file's services, which its deploy names.
	if made >= 0 && !sameFile(*held[made], st) {
		return held[made].ID, nil
	}
	declared, err := b.declared(ctx, projectID, ask)
	if err != nil {
		return "", err
	}
	if made >= 0 {
		return held[made].ID, b.deploy.CompleteStack(ctx, held[made].ID, declared)
	}
	stack, err := b.deploy.CreateStack(ctx, st, declared)
	if err != nil {
		return "", err
	}
	return stack.ID, nil
}

// sameFile reports that two stacks deploy the same way from the same compose file or Dockerfile.
func sameFile(a, b deploy.Stack) bool {
	return a.Strategy == b.Strategy && a.ComposePath == b.ComposePath &&
		a.BuildSource.ComposePath == b.BuildSource.ComposePath && a.BuildSource.Dockerfile == b.BuildSource.Dockerfile
}

// declared is the services the stack's file names, so its hostname has one to go to before the first deploy.
func (b newServiceBuilds) declared(ctx context.Context, projectID string, ask newservice.StackAsk) (map[string]deploy.Declared, error) {
	workspaceID, err := fieldOf(ctx, projectID, b.projects.Get, workspaceOfProject)
	if err != nil {
		return nil, err
	}
	scan, err := b.github.repos.Scan(ctx, workspaceID, ask.Owner, ask.Repo, ask.Branch, "")
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(scan.Candidates, func(c repository.Candidate) bool { return c.Path == ask.Path })
	if at < 0 {
		return nil, fmt.Errorf("%w: %s/%s has no %s to deploy", apperrs.ErrInvalid, ask.Owner, ask.Repo, ask.Path)
	}
	out := map[string]deploy.Declared{}
	for _, svc := range scan.Candidates[at].Services {
		d := deploy.Declared{Image: svc.Image, EnvKeys: svc.EnvKeys}
		if svc.Build != nil {
			d.Build = cmp.Or(svc.Build.Dockerfile, svc.Build.Context)
		}
		for _, p := range svc.Ports {
			d.Ports = append(d.Ports, strconv.Itoa(p))
		}
		name := svc.Name
		if ask.Kind != string(repository.KindCompose) {
			name = deploy.Slug(ask.Name, 63)
		}
		out[name] = d
	}
	return out, nil
}

// Deploy starts the stack's first deploy, and finds it when an interrupted step started it already.
func (b newServiceBuilds) Deploy(ctx context.Context, stackID string) (string, error) {
	recent, err := b.deploy.RecentByStackID(ctx, stackID, 1)
	if err != nil {
		return "", err
	}
	if len(recent) > 0 {
		return recent[0].ID, nil
	}
	st, err := b.deploy.GetStack(ctx, stackID)
	if err != nil {
		return "", err
	}
	if st.BuildSource == nil {
		return "", fmt.Errorf("%w: %s builds from no repository any more", apperrs.ErrConflict, st.Name)
	}
	a, _ := identity.ActorFromCtx(ctx)
	by := a.ID
	if a.MCP {
		by += ":mcp"
	}
	d, err := b.deploy.Deploy(ctx, deploy.DeployRequest{StackID: st.ID, Ref: st.BuildSource.Branch, TriggeredBy: by})
	if err != nil {
		return "", err
	}
	return d.ID, nil
}

// zone is the connected DNS zone a hostname sits in. unread is set when the zones could not be read.
func (b newServiceBuilds) zone(ctx context.Context, hostname string) (z dns.Zone, unread bool, err error) {
	zones, err := b.dns.ListZones(ctx)
	if err != nil {
		return z, !refuses(err) && ctx.Err() == nil, err
	}
	found := zoneOf(zones, hostname)
	if found == nil {
		return z, false, fmt.Errorf("%w: no DNS zone connected here holds %s", apperrs.ErrInvalid, hostname)
	}
	return *found, false, nil
}

func (b newServiceBuilds) CheckHostname(ctx context.Context, ask newservice.HostnameAsk) (newservice.HostnameAnswer, error) {
	zone, unread, err := b.zone(ctx, ask.Hostname)
	if unread {
		return newservice.HostnameAnswer{Refused: "the DNS zones can't be read now", Unread: true}, nil
	}
	if err != nil {
		return newservice.HostnameAnswer{}, err
	}
	st := stackFor("", ask.Stack)
	st.Slug = deploy.Slug(st.Name, 63)
	pv, err := b.dns.PreviewExposureOn(ctx, dns.CreateExposureInput{Hostname: ask.Hostname, Port: ask.Port, ZoneID: zone.ID, Zone: zone.Name, Trial: true},
		*exposureTargetFor(&st, &deploy.Container{Name: ask.Service}))
	if err != nil {
		return newservice.HostnameAnswer{}, err
	}
	a, err := b.answer(ctx, pv)
	return newservice.HostnameAnswer{Refused: a.Refused, Unread: pv.Unread, Starts: a.Starts, Replaces: a.Replaces}, err
}

func (b newServiceBuilds) AddHostname(ctx context.Context, ask newservice.HostnameAsk) error {
	containers, err := b.deploy.ListServices(ctx, ask.StackID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(containers, func(c *deploy.Container) bool {
		return c.Name == ask.Service || (ask.Service == "" && len(containers) == 1)
	})
	if at < 0 {
		return fmt.Errorf("%w: the stack has no service called %s", apperrs.ErrConflict, ask.Service)
	}
	// What an interrupted step added already is there, which the preview would call in use.
	added, err := b.dns.ExposuresOfStacks(ctx, []string{ask.StackID})
	if err != nil {
		return err
	}
	if slices.ContainsFunc(added[ask.StackID], func(e *dns.Exposure) bool {
		return e.Hostname == ask.Hostname && e.ServiceID == containers[at].ID && e.Port == ask.Port
	}) {
		return nil
	}
	zone, unread, err := b.zone(ctx, ask.Hostname)
	if unread {
		return fmt.Errorf("%w: the DNS zones can't be read now: %s", apperrs.ErrConflict, httpx.Message(err))
	}
	if err != nil {
		return err
	}
	in := dns.CreateExposureInput{Hostname: ask.Hostname, ServiceID: containers[at].ID, Port: ask.Port, ZoneID: zone.ID, Zone: zone.Name, Trial: true}
	previews, err := b.dns.PreviewExposures(ctx, []dns.CreateExposureInput{in})
	if err != nil {
		return err
	}
	a, err := b.answer(ctx, previews[0])
	if err != nil {
		return err
	}
	if a.Refused != "" {
		return fmt.Errorf("%w: %s", apperrs.ErrConflict, a.Refused)
	}
	_, err = b.dns.CreateExposure(ctx, in)
	return err
}
