package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/workspace"
)

func stackSyncDeps(store *storage.Store, a *access.Service, w *workspace.Service, git gitProviderRouter, d *deploy.Service, n *dns.Service) stacksync.Deps {
	return stacksync.Deps{
		Repo: store.StackSyncs, Repos: issueRepos{workspace: w}, Files: stackFiles{git: git}, Accounts: activeAccounts(activeAccount(store.Users)), Gate: a,
		Stacks: syncedStacks{deploy: d, dns: n, access: a},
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
	// Not found here is the host's sign-in, not the file, which the caller would say is missing from the branch.
	if _, key := repohost.Split(owner); key == "" && errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s/%s can't be read: connect GitHub in Settings → Connectors", apperrs.ErrInvalid, owner, repo)
	}
	if err != nil {
		return nil, err
	}
	return p.GetFile(ctx, owner, repo, "", path)
}

// syncedStacks adapts deploy and dns to the stacks file, each call through the use-case a person's own click takes.
type syncedStacks struct {
	deploy *deploy.Service
	dns    *dns.Service
	access *access.Service
}

func (s syncedStacks) List(ctx context.Context, projectID string) ([]stacksync.Stack, error) {
	stacks, services, err := s.deploy.ListStacksWithServices(ctx, projectID)
	if err != nil {
		return nil, err
	}
	stackIDs := make([]string, len(stacks))
	for i, st := range stacks {
		stackIDs[i] = st.ID
	}
	exposures, err := s.dns.ExposuresOfStacks(ctx, stackIDs)
	if err != nil {
		return nil, err
	}
	out := make([]stacksync.Stack, 0, len(stacks))
	for _, st := range stacks {
		out = append(out, toSyncedStack(st, services[st.ID], exposures[st.ID]))
	}
	slices.SortFunc(out, func(a, b stacksync.Stack) int {
		return strings.Compare(a.Name+"\x00"+a.Machine, b.Name+"\x00"+b.Machine)
	})
	return out, nil
}

func toSyncedStack(st *deploy.Stack, containers []*deploy.Container, exposures []*dns.Exposure) stacksync.Stack {
	out := stacksync.Stack{
		ID: st.ID, Name: st.Name, Slug: st.Slug, Machine: st.Machine, Strategy: string(st.Strategy), Compose: st.ComposePath,
		Ports: st.Ports, Env: slices.Sorted(maps.Keys(st.Env)), Template: st.Template, Imported: !st.Managed,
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
		st = *cur
	}
	return editOver(st, projectID, e)
}

func editOver(st deploy.Stack, projectID string, e stacksync.Edit) (deploy.Stack, error) {
	if st.ProjectID != projectID {
		return st, fmt.Errorf("%w: stack %s", apperrs.ErrNotFound, e.Name)
	}
	st.Name = e.Name
	if e.Ports != nil {
		st.Ports = *e.Ports
	}
	over(&st.ComposePath, e.Compose)
	st.BuildSource = editedSource(st, e)
	return st, nil
}

func over(stored, file *string) {
	if file != nil {
		*stored = *file
	}
}

// editedSource is the build source of st, whose compose path is the file's already, with the file's repository over it.
func editedSource(st deploy.Stack, e stacksync.Edit) *deploy.BuildSource {
	if st.BuildSource == nil && e.Repository == nil && e.Branch == nil && e.Dockerfile == nil {
		return nil
	}
	bs := deploy.BuildSource{ComposePath: st.ComposePath}
	if st.BuildSource != nil {
		bs = *st.BuildSource
	}
	if e.Repository != nil {
		bs.RepoOwner, bs.RepoName, _ = strings.Cut(*e.Repository, "/")
	}
	over(&bs.Branch, e.Branch)
	over(&bs.Dockerfile, e.Dockerfile)
	// A source with no compose path of its own redeploys an image on a push; the file must not make it a build.
	if bs.ComposePath != "" {
		over(&bs.ComposePath, e.Compose)
	}
	return &bs
}

func (s syncedStacks) Check(ctx context.Context, projectID string, e stacksync.Edit) error {
	st, err := s.edited(ctx, projectID, e)
	if err != nil {
		return err
	}
	return s.deploy.CheckStack(ctx, st)
}

func (s syncedStacks) Save(ctx context.Context, projectID string, e stacksync.Edit) error {
	if e.StackID == "" {
		st, err := s.edited(ctx, projectID, e)
		if err == nil {
			err = s.deploy.CheckStack(ctx, st)
		}
		if err != nil {
			return err
		}
		_, err = s.deploy.CreateStack(ctx, st, nil)
		return err
	}
	_, err := s.deploy.ChangeStack(ctx, e.StackID, func(cur deploy.Stack) (deploy.Stack, error) {
		st, err := editOver(cur, projectID, e)
		if err != nil {
			return st, err
		}
		// Asked again here: an update given its first repository would attach one the project does not have.
		return st, s.deploy.CheckStack(ctx, st)
	})
	return err
}

// hostname is an ask as dns takes it, once the caller may change the stack; dns answers for the rest.
func (s syncedStacks) hostname(ctx context.Context, ask stacksync.HostnameAsk, zones []dns.Zone) (dns.CreateExposureInput, error) {
	st, err := s.deploy.StackFor(ctx, ask.StackID, permissions.StacksWrite)
	if err != nil {
		return dns.CreateExposureInput{}, err
	}
	containers, err := s.deploy.ListServices(ctx, ask.StackID)
	if err != nil {
		return dns.CreateExposureInput{}, err
	}
	at := slices.IndexFunc(containers, func(c *deploy.Container) bool { return c.Name == ask.Route.Service })
	if at < 0 {
		return dns.CreateExposureInput{}, fmt.Errorf("%w: %s has no service called %s", apperrs.ErrNotFound, st.Name, ask.Route.Service)
	}
	zone := zoneOf(zones, ask.Route.Hostname)
	if zone == nil {
		return dns.CreateExposureInput{}, fmt.Errorf("%w: no DNS zone connected here holds this hostname", apperrs.ErrInvalid)
	}
	return dns.CreateExposureInput{
		Hostname: ask.Route.Hostname, ServiceID: containers[at].ID, Port: ask.Route.Port, ZoneID: zone.ID, Zone: zone.Name, Trial: true,
	}, nil
}

func (s syncedStacks) CheckHostnames(ctx context.Context, asks []stacksync.HostnameAsk) ([]stacksync.HostnameAnswer, error) {
	answers, _, err := s.checkHostnames(ctx, asks)
	return answers, err
}

// checkHostnames also returns the inputs it checked, so an apply creates exactly what was answered for.
func (s syncedStacks) checkHostnames(ctx context.Context, asks []stacksync.HostnameAsk) ([]stacksync.HostnameAnswer, []dns.CreateExposureInput, error) {
	if err := s.access.RequireAnywhere(ctx, permissions.DNSWrite); err != nil {
		return nil, nil, err
	}
	zones, err := s.dns.ListZones(ctx)
	if err != nil {
		if permissions.Refused(err) || ctx.Err() != nil {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("%w: the DNS zones can't be read now; check the Cloudflare connector, then compare again", apperrs.ErrConflict)
	}
	answers := make([]stacksync.HostnameAnswer, len(asks))
	var ins []dns.CreateExposureInput
	var of []int
	for i, ask := range asks {
		in, err := s.hostname(ctx, ask, zones)
		if err != nil {
			if !refuses(err) {
				return nil, nil, err
			}
			answers[i].Refused = httpx.Message(err)
			continue
		}
		ins, of = append(ins, in), append(of, i)
	}
	previews, err := s.dns.PreviewExposures(ctx, ins)
	if err != nil {
		return nil, nil, err
	}
	for n, pv := range previews {
		if answers[of[n]], err = s.answer(ctx, pv); err != nil {
			return nil, nil, err
		}
	}
	return answers, ins, nil
}

func refuses(err error) bool {
	return errors.Is(err, apperrs.ErrInvalid) || errors.Is(err, apperrs.ErrConflict) || permissions.Refused(err)
}

func (s syncedStacks) answer(ctx context.Context, pv dns.ExposurePreview) (stacksync.HostnameAnswer, error) {
	a := stacksync.HostnameAnswer{Replaces: pv.Replaces}
	if pv.Waits {
		a.Waits = "the gateway added before it goes on trial. Keep that, then compare again."
		return a, nil
	}
	err := pv.Refused
	if err == nil && pv.Gateway != nil {
		a.Starts = "cloudflared is deployed on " + pv.Gateway.Target + " first"
		if pv.Gateway.Kind == dns.GatewayProxy {
			a.Starts = "Traefik is deployed on " + pv.Gateway.Target + " first, on its ports 80 and 443"
		}
		err = s.checkGateway(ctx, *pv.Gateway)
	}
	if err == nil {
		return a, nil
	}
	if !refuses(err) {
		return a, err
	}
	a.Refused = httpx.Message(err)
	return a, nil
}

// checkGateway answers what dnsProvisioner.Provision would refuse the caller's gateway for.
func (s syncedStacks) checkGateway(ctx context.Context, g dns.CreateGatewayInput) error {
	if err := s.access.RequireAnywhere(ctx, permissions.DeploysWrite); err != nil {
		return err
	}
	st := deploy.Stack{Name: cmp.Or(g.Name, "traefik-"+ids.New()), Machine: g.Target, Strategy: deploy.StrategyRun, DockerNetwork: g.DockerNetwork}
	existing, err := s.deploy.StackOn(ctx, st.Name, st.Machine)
	if err == nil && existing.ProjectID != "" {
		return fmt.Errorf("%w: a project's stack is named %q already, which its gateway would be", apperrs.ErrConflict, st.Name)
	}
	if err == nil {
		st = *existing
	}
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	return s.deploy.CheckStack(ctx, st)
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

func (s syncedStacks) AddHostname(ctx context.Context, ask stacksync.HostnameAsk, starts string) error {
	answers, ins, err := s.checkHostnames(ctx, []stacksync.HostnameAsk{ask})
	if err != nil {
		return err
	}
	if a := answers[0]; a.Refused != "" {
		return fmt.Errorf("%w: %s: %s", apperrs.ErrConflict, ask.Route.Hostname, a.Refused)
	}
	if answers[0].Starts != starts {
		return fmt.Errorf("%w: the machine's gateway changed since that plan; compare again", apperrs.ErrConflict)
	}
	_, err = s.dns.CreateExposure(ctx, ins[0])
	return err
}
