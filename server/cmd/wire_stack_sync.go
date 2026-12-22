package main

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/workspace"
)

func stackSyncDeps(store *storage.Store, a *access.Service, w *workspace.Service, git gitProviderRouter, d *deploy.Service, n *dns.Service) stacksync.Deps {
	return stacksync.Deps{
		Repo: store.StackSyncs, Repos: issueRepos{workspace: w}, Files: stackFiles{git: git}, Accounts: activeAccounts(activeAccount(store.Users)), Gate: a,
		Stacks: syncedStacks{deploy: d, dns: n, access: a, instanceURL: dnsSettingsAdapter{store.Settings}.GetInstanceURL},
		Slug:   func(name string) string { return deploy.Slug(name, 63) },
	}
}

type activeAccounts func(context.Context, string) (bool, error)

func (f activeAccounts) Active(ctx context.Context, userID string) (bool, error) {
	return f(ctx, userID)
}

// stackFiles reads a project's stacks file at the head of its repository's default branch.
type stackFiles struct {
	git issueGit
}

func (f stackFiles) Read(ctx context.Context, owner, repo, path string) ([]byte, error) {
	p, err := f.git.resolve(ctx, owner, repo)
	if err != nil {
		return nil, err
	}
	return p.GetFile(ctx, owner, repo, "", path)
}

// syncedStacks adapts deploy and dns to the stacks file, each call through the use-case a person's own click takes.
type syncedStacks struct {
	deploy      *deploy.Service
	dns         *dns.Service
	access      *access.Service
	instanceURL func(context.Context) (string, error)
}

func (s syncedStacks) List(ctx context.Context, projectID string) ([]stacksync.Stack, error) {
	stacks, err := s.deploy.ListStacks(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]stacksync.Stack, 0, len(stacks))
	for _, st := range stacks {
		containers, err := s.deploy.ListServices(ctx, st.ID)
		if err != nil {
			return nil, err
		}
		exposures, err := s.dns.StackExposures(ctx, st.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, toSyncedStack(st, containers, exposures))
	}
	slices.SortFunc(out, func(a, b stacksync.Stack) int {
		return strings.Compare(a.Name+"\x00"+a.Machine, b.Name+"\x00"+b.Machine)
	})
	return out, nil
}

func toSyncedStack(st *deploy.Stack, containers []*deploy.Container, exposures []*dns.Exposure) stacksync.Stack {
	out := stacksync.Stack{
		ID: st.ID, Name: st.Name, Slug: st.Slug, Machine: st.Machine, Strategy: string(st.Strategy), Compose: st.ComposePath,
		Ports: st.Ports, Env: slices.Sorted(maps.Keys(st.Env)), Template: st.Template,
	}
	if bs := st.BuildSource; bs != nil {
		out.Repository, out.Branch, out.Dockerfile = bs.RepoOwner+"/"+bs.RepoName, bs.Branch, bs.Dockerfile
	}
	names := make(map[string]string, len(containers))
	for _, c := range containers {
		names[c.ID] = c.Name
		// Before the first deploy a stack has one stand-in row, which nothing can be routed to yet.
		if !deploy.IsPlaceholder(st, c) {
			out.Services = append(out.Services, c.Name)
		}
	}
	for _, e := range exposures {
		out.Routes = append(out.Routes, stacksync.Route{Hostname: e.Hostname, Service: names[e.ServiceID], Port: e.Port})
	}
	return out
}

// edited is the stack as the edit leaves it: the stored one with the file's fields over it, or a new one in the project.
func (s syncedStacks) edited(ctx context.Context, projectID string, e stacksync.Edit) (deploy.Stack, error) {
	st := deploy.Stack{ProjectID: projectID, Machine: e.Machine, Strategy: deploy.StrategyCompose}
	if e.StackID != "" {
		// Read for a write, so the values of its variables come with it: a masked read saved back would empty them.
		cur, err := s.deploy.StackFor(ctx, e.StackID, permissions.StacksWrite)
		if err != nil {
			return st, err
		}
		if cur.ProjectID != projectID {
			return st, fmt.Errorf("%w: stack %s", apperrs.ErrNotFound, e.Name)
		}
		st = *cur
	}
	st.Name = e.Name
	if e.Ports != nil {
		st.Ports = *e.Ports
	}
	if e.Compose != nil {
		st.ComposePath = *e.Compose
	}
	if st.BuildSource == nil && e.Repository == nil && e.Branch == nil && e.Dockerfile == nil {
		return st, nil
	}
	bs := deploy.BuildSource{}
	if st.BuildSource != nil {
		bs = *st.BuildSource
	}
	if e.Repository != nil {
		bs.RepoOwner, bs.RepoName, _ = strings.Cut(*e.Repository, "/")
	}
	if e.Branch != nil {
		bs.Branch = *e.Branch
	}
	if e.Dockerfile != nil {
		bs.Dockerfile = *e.Dockerfile
	}
	if e.Compose != nil {
		bs.ComposePath = *e.Compose
	}
	st.BuildSource = &bs
	return st, nil
}

func (s syncedStacks) Check(ctx context.Context, projectID string, e stacksync.Edit) error {
	st, err := s.edited(ctx, projectID, e)
	if err != nil {
		return err
	}
	return s.deploy.CheckStack(ctx, st)
}

func (s syncedStacks) Save(ctx context.Context, projectID string, e stacksync.Edit) error {
	st, err := s.edited(ctx, projectID, e)
	if err != nil {
		return err
	}
	// Asked again here: an update given its first repository would attach one the project does not have.
	if err := s.deploy.CheckStack(ctx, st); err != nil {
		return err
	}
	if e.StackID == "" {
		_, err = s.deploy.CreateStack(ctx, st, nil)
		return err
	}
	_, err = s.deploy.UpdateStack(ctx, st)
	return err
}

func (s syncedStacks) CheckHostnames(ctx context.Context, hostnames []string) (map[string]string, error) {
	if err := s.access.RequireAnywhere(ctx, permissions.DNSWrite); err != nil {
		return nil, err
	}
	taken, err := s.takenHostnames(ctx)
	if err != nil {
		return nil, err
	}
	zones, err := s.dns.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	refused := map[string]string{}
	for _, h := range hostnames {
		if zoneOf(zones, h) == nil {
			refused[h] = "no DNS zone connected here holds this hostname"
		}
		if taken[h] {
			refused[h] = "this hostname is already in use"
		}
	}
	return refused, nil
}

// takenHostnames is every hostname something on the instance answers at, the instance itself included; the refusal never
// says whose, since it may be another project's.
func (s syncedStacks) takenHostnames(ctx context.Context) (map[string]bool, error) {
	exposures, err := s.dns.ListExposures(ctx)
	if err != nil {
		return nil, err
	}
	services, err := s.dns.ListServiceHostnames(ctx)
	if err != nil {
		return nil, err
	}
	instance, err := s.instanceURL(ctx)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	if u, err := url.Parse(instance); err == nil {
		taken[strings.ToLower(u.Hostname())] = true
	}
	for _, e := range exposures {
		taken[strings.ToLower(e.Hostname)] = true
	}
	for _, h := range services {
		taken[strings.ToLower(h.Hostname)] = true
	}
	return taken, nil
}

// zoneOf is the longest zone the hostname sits in, so app.dev.example.com goes to dev.example.com where both exist.
func zoneOf(zones []dns.Zone, hostname string) *dns.Zone {
	var best *dns.Zone
	for i := range zones {
		z := &zones[i]
		if (hostname == z.Name || strings.HasSuffix(hostname, "."+z.Name)) && (best == nil || len(z.Name) > len(best.Name)) {
			best = z
		}
	}
	return best
}

func (s syncedStacks) AddHostname(ctx context.Context, stackID string, r stacksync.Route) error {
	st, err := s.deploy.StackFor(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return err
	}
	refused, err := s.CheckHostnames(ctx, []string{r.Hostname})
	if err != nil {
		return err
	}
	if why := refused[r.Hostname]; why != "" {
		return fmt.Errorf("%w: %s: %s", apperrs.ErrConflict, r.Hostname, why)
	}
	containers, err := s.deploy.ListServices(ctx, stackID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(containers, func(c *deploy.Container) bool { return c.Name == r.Service })
	if at < 0 {
		return fmt.Errorf("%w: %s has no service called %s", apperrs.ErrNotFound, st.Name, r.Service)
	}
	zones, err := s.dns.ListZones(ctx)
	if err != nil {
		return err
	}
	zone := zoneOf(zones, r.Hostname)
	if zone == nil {
		return fmt.Errorf("%w: no DNS zone connected here holds %s", apperrs.ErrInvalid, r.Hostname)
	}
	_, err = s.dns.CreateExposure(ctx, dns.CreateExposureInput{
		Hostname: r.Hostname, ServiceID: containers[at].ID, Port: r.Port, ZoneID: zone.ID, Zone: zone.Name, Trial: true,
	})
	return err
}
