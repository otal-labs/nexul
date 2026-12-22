package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// HandlePush deploys the branch for every base stack with a matching branch deploy rule.
func (s *Service) HandlePush(ctx context.Context, ev eventbus.Event) error {
	var p PushTrigger
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse push trigger: %w", err))
	}
	if p.Repo == "" || p.Branch == "" {
		return apperrs.Fatal(fmt.Errorf("%w: push trigger missing repo or branch", apperrs.ErrInvalid))
	}
	bases, err := s.stacks.ListByBuildRepo(ctx, p.Owner, p.Repo)
	if err != nil {
		return fmt.Errorf("list stacks for repo %s/%s: %w", p.Owner, p.Repo, err)
	}
	var errs []error
	for _, base := range bases {
		rule, ok := matchingRule(base.BranchDeployRules, p.Branch)
		if !ok {
			continue
		}
		if err := s.applyBranchDeployRule(ctx, base, rule, p); err != nil {
			errs = append(errs, fmt.Errorf("branch deploy %s@%s: %w", base.Name, p.Branch, err))
		}
	}
	return errors.Join(errs...)
}

// HandleBranchDeleted tears down the copies made for the branch under a matching rule; an in-place rule has none.
func (s *Service) HandleBranchDeleted(ctx context.Context, ev eventbus.Event) error {
	var p BranchDeletedTrigger
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse branch-deleted trigger: %w", err))
	}
	if p.Repo == "" || p.Branch == "" {
		return apperrs.Fatal(fmt.Errorf("%w: branch-deleted trigger missing repo or branch", apperrs.ErrInvalid))
	}
	bases, err := s.stacks.ListByBuildRepo(ctx, p.Owner, p.Repo)
	if err != nil {
		return fmt.Errorf("list stacks for repo %s/%s: %w", p.Owner, p.Repo, err)
	}
	var errs []error
	for _, base := range bases {
		rule, ok := matchingRule(base.BranchDeployRules, p.Branch)
		if !ok || !rule.DerivesClone() {
			continue
		}
		copies, err := s.stacks.ListByDerivedFrom(ctx, base.ID)
		if err != nil {
			errs = append(errs, fmt.Errorf("teardown %s@%s: %w", base.Name, p.Branch, err))
			continue
		}
		for _, c := range copies {
			// Not found by its name: another branch's copy, or a stack nobody derived, can have the same one.
			if c.Branch != p.Branch {
				continue
			}
			if err := s.DeleteStack(ctx, c.ID); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
				errs = append(errs, fmt.Errorf("teardown %s: %w", c.Name, err))
			}
		}
	}
	return errors.Join(errs...)
}

// matchingRule returns the first rule whose pattern matches branch.
func matchingRule(rules []BranchDeployRule, branch string) (BranchDeployRule, bool) {
	for _, r := range rules {
		if r.Matches(branch) {
			return r, true
		}
	}
	return BranchDeployRule{}, false
}

// applyBranchDeployRule resolves the target, triggers its deploy, and ensures its hostname exposure if templated.
func (s *Service) applyBranchDeployRule(ctx context.Context, base *Stack, rule BranchDeployRule, p PushTrigger) error {
	target := base
	if rule.DerivesClone() {
		derived, err := s.upsertBranchDeployment(ctx, base, rule, p.Branch)
		if err != nil {
			return err
		}
		target = derived
	}
	if err := s.deployBranchTarget(ctx, target, base, p); err != nil {
		return err
	}
	if rule.HostnameTemplate != "" {
		if err := s.ensureBranchExposure(ctx, base, target, rule, p.Branch); err != nil {
			return err
		}
	}
	return nil
}

// upsertBranchDeployment creates or refreshes the derived clone; a collision with another stack is a clear error.
func (s *Service) upsertBranchDeployment(ctx context.Context, base *Stack, rule BranchDeployRule, branch string) (*Stack, error) {
	name := base.Name + "-" + rule.CloneSuffix(branch)
	existing, err := s.stacks.GetBySlugAndMachine(ctx, Slug(name, dnsLabelMaxLen), base.Machine)
	if err != nil {
		if !errors.Is(err, apperrs.ErrNotFound) {
			return nil, fmt.Errorf("get branch deployment %s: %w", name, err)
		}
		services, err := s.servicesOf(ctx, base)
		if err != nil {
			return nil, err
		}
		created, err := s.CreateStack(ctx, Stack{
			ProjectID:     base.ProjectID,
			Name:          name,
			Machine:       base.Machine,
			Strategy:      base.Strategy,
			ComposePath:   base.ComposePath,
			Env:           rule.ApplyOverrides(base.Env),
			DockerNetwork: rule.DockerNetwork,
			BuildSource:   base.BuildSource,
			DerivedFrom:   base.ID,
			Branch:        branch,
		}, services)
		if err != nil {
			return nil, fmt.Errorf("create branch deployment %s: %w", name, err)
		}
		return created, nil
	}
	if existing.DerivedFrom != base.ID || existing.Branch != branch {
		return nil, fmt.Errorf("%w: stack name %q is already in use and is not this branch's deployment", apperrs.ErrConflict, name)
	}
	existing.Strategy = base.Strategy
	existing.ComposePath = base.ComposePath
	existing.Env = rule.ApplyOverrides(base.Env)
	existing.DockerNetwork = rule.DockerNetwork
	existing.BuildSource = base.BuildSource
	updated, err := s.UpdateStack(ctx, *existing)
	if err != nil {
		return nil, fmt.Errorf("update branch deployment %s: %w", name, err)
	}
	return updated, nil
}

// deployBranchTarget builds from the ref when buildable, else redeploys the last healthy image.
func (s *Service) deployBranchTarget(ctx context.Context, target, base *Stack, p PushTrigger) error {
	req := DeployRequest{
		StackID:  target.ID,
		RuleName: fmt.Sprintf("push:%s/%s@%s", p.Owner, p.Repo, p.Branch),
	}
	if base.BuildSource.Buildable() {
		req.Ref = p.SHA
		return s.deployUnlessConflict(ctx, target, req)
	}
	last, err := s.repo.LastHealthy(ctx, target.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve image to redeploy %s: %w", target.Name, err)
	}
	req.Image = last.Image
	return s.deployUnlessConflict(ctx, target, req)
}

// deployUnlessConflict treats an already-running deploy of the same stack as done, not as a failure.
func (s *Service) deployUnlessConflict(ctx context.Context, target *Stack, req DeployRequest) error {
	_, err := s.Deploy(ctx, req)
	if errors.Is(err, apperrs.ErrConflict) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("deploy %s: %w", target.Name, err)
	}
	return nil
}

// ensureBranchExposure exposes target's hostname (rule template + HostnameLabel) on the rule's configured port, and with
// ExposeAll one more for each other service base exposes.
func (s *Service) ensureBranchExposure(ctx context.Context, base, target *Stack, rule BranchDeployRule, branch string) error {
	if s.exposures == nil {
		return nil
	}
	containers, err := s.runnable(ctx, target)
	if err != nil {
		return err
	}
	routes, err := s.baseRoutes(ctx, base)
	if err != nil {
		return err
	}
	main := serviceOnPort(containers, routes, rule.Port)
	if main == nil {
		return apperrs.Fatal(fmt.Errorf("%w: cannot tell which service of %s listens on port %d; give that service a hostname on %s first", apperrs.ErrInvalid, target.Name, rule.Port, base.Name))
	}
	hostname := strings.ReplaceAll(rule.HostnameTemplate, "{branch}", rule.HostnameLabel(branch))
	want := []HostnameRoute{{Hostname: hostname, ContainerID: main.ID, Port: rule.Port}}
	if rule.ExposeAll && rule.DerivesClone() {
		want = append(want, otherRoutes(containers, routes, main, rule.Port, hostname)...)
	}
	if err := s.exposures.EnsureExposures(ctx, target, rule.DockerNetwork, want); err != nil {
		return fmt.Errorf("expose %s at %s: %w", target.Name, hostname, err)
	}
	return nil
}

// serviceRoute is a hostname's service and port on the base stack; a run stack's one service is "", since its copy's has
// another name.
type serviceRoute struct {
	service string
	port    int
}

// baseRoutes lists what base's hostnames reach, oldest first and each once.
func (s *Service) baseRoutes(ctx context.Context, base *Stack) ([]serviceRoute, error) {
	hostnames, err := s.exposures.HostnamesOf(ctx, base.ID)
	if err != nil {
		return nil, fmt.Errorf("hostnames of %s: %w", base.Name, err)
	}
	containers, err := s.services.ListByStack(ctx, base.ID)
	if err != nil {
		return nil, fmt.Errorf("services of %s: %w", base.Name, err)
	}
	var out []serviceRoute
	for _, h := range hostnames {
		i := slices.IndexFunc(containers, func(c *Container) bool { return c.ID == h.ContainerID })
		if i < 0 {
			continue
		}
		r := serviceRoute{service: containers[i].Name, port: h.Port}
		if base.Strategy == StrategyRun {
			r.service = ""
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// runnable lists a stack's services without its placeholder, unless that is all it has yet.
func (s *Service) runnable(ctx context.Context, stack *Stack) ([]*Container, error) {
	all, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("services of %s: %w", stack.Name, err)
	}
	services := slices.DeleteFunc(slices.Clone(all), func(c *Container) bool { return IsPlaceholder(stack, c) })
	if len(services) == 0 {
		return all, nil
	}
	return services, nil
}

// serviceOnPort is the service port belongs to: the only one, else the one the base exposes on it, else the only one that
// says it listens there; nil when nobody can say.
func serviceOnPort(containers []*Container, routes []serviceRoute, port int) *Container {
	if len(containers) == 1 {
		return containers[0]
	}
	for _, r := range routes {
		if c := containerNamed(containers, r.service); r.port == port && c != nil {
			return c
		}
	}
	listening := slices.DeleteFunc(slices.Clone(containers), func(c *Container) bool { return !listensOn(c, port) })
	if len(listening) != 1 {
		return nil
	}
	return listening[0]
}

func containerNamed(containers []*Container, name string) *Container {
	if name == "" && len(containers) == 1 {
		return containers[0]
	}
	i := slices.IndexFunc(containers, func(c *Container) bool { return c.Name == name })
	if i < 0 {
		return nil
	}
	return containers[i]
}

// listensOn reads both port shapes, "8080:80/tcp" and "80": the container's own port is the last one.
func listensOn(c *Container, port int) bool {
	return slices.ContainsFunc(slices.Concat(c.Ports, c.Declared.Ports), func(p string) bool {
		p, _, _ = strings.Cut(p, "/")
		return p[strings.LastIndexByte(p, ':')+1:] == strconv.Itoa(port)
	})
}

// otherRoutes is a hostname for each service and port routes holds beside main's, named after hostname and the service.
func otherRoutes(containers []*Container, routes []serviceRoute, main *Container, port int, hostname string) []HostnameRoute {
	var out []HostnameRoute
	taken := map[string]bool{main.Name: true}
	for _, r := range routes {
		c := containerNamed(containers, r.service)
		if c == nil || (c.ID == main.ID && r.port == port) {
			continue
		}
		suffix := Slug(c.Name, dnsLabelMaxLen)
		if taken[c.Name] {
			suffix = strconv.Itoa(r.port)
			if c.ID != main.ID {
				suffix = Slug(c.Name, dnsLabelMaxLen) + "-" + suffix
			}
		}
		taken[c.Name] = true
		out = append(out, HostnameRoute{Hostname: besideHostname(hostname, suffix), ContainerID: c.ID, Port: r.port})
	}
	return out
}

// besideHostname puts suffix after hostname's first label, cut to fit one: x.example.com and api is x-api.example.com, which
// a certificate for *.example.com still covers.
func besideHostname(hostname, suffix string) string {
	label, rest, _ := strings.Cut(hostname, ".")
	if room := dnsLabelMaxLen - len(suffix) - 1; len(label) > room {
		label = strings.TrimRight(label[:max(room, 0)], "-")
	}
	return label + "-" + suffix + "." + rest
}

// servicesOf is what a copy of base starts, so a hostname finds its service before the copy's first deploy; nil, which
// leaves a placeholder, until base has run once.
func (s *Service) servicesOf(ctx context.Context, base *Stack) (map[string]Declared, error) {
	if base.Strategy != StrategyCompose {
		return nil, nil
	}
	containers, err := s.services.ListByStack(ctx, base.ID)
	if err != nil {
		return nil, fmt.Errorf("services of %s: %w", base.Name, err)
	}
	out := make(map[string]Declared, len(containers))
	for _, c := range containers {
		if !IsPlaceholder(base, c) && c.Status != ServiceStatusStopped {
			out[c.Name] = c.Declared
		}
	}
	return out, nil
}
