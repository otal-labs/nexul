package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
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
	p.at = ev.Timestamp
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

// HandleBranchDeleted tears down the copies made for the branch under a matching rule; an in-place rule has none, only a
// push of the branch that may still wait.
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
		if !ok {
			continue
		}
		if !rule.DerivesClone() {
			errs = append(errs, s.dropPushOf(ctx, base, pushRule(p.Owner, p.Repo, p.Branch)))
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
		if err != nil || derived == nil {
			return err
		}
		if err := s.closeIfAsked(ctx, base.ID, derived); err != nil {
			return err
		}
		target = derived
	}
	err := s.deployBranchTarget(ctx, target, base, p)
	if err == nil && rule.HostnameTemplate != "" {
		err = s.ensureBranchExposure(ctx, base, target, rule, p.Branch)
	}
	if err == nil {
		return nil
	}
	// Its branch was deleted meanwhile: the push delivered again would make the copy again, which nothing then removes.
	if _, gone := s.stacks.GetByID(ctx, target.ID); errors.Is(gone, apperrs.ErrNotFound) {
		return nil
	}
	return err
}

// upsertBranchDeployment creates or refreshes the derived clone, nil when its base has been deleted since the push read it;
// a collision with another stack is a clear error.
func (s *Service) upsertBranchDeployment(ctx context.Context, base *Stack, rule BranchDeployRule, branch string) (*Stack, error) {
	if err := base.requireEnv(); err != nil {
		return nil, err
	}
	defer s.stackTurn(base.ID)()
	if _, err := s.stacks.GetByID(ctx, base.ID); err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get stack %s: %w", base.Name, err)
	}
	name := limits.NameWith(base.Name, "-"+rule.CloneSuffix(branch))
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
			BuildMachine:  base.BuildMachine,
			Strategy:      base.Strategy,
			ComposePath:   base.ComposePath,
			Env:           rule.ApplyOverrides(base.Env),
			DockerNetwork: rule.DockerNetwork,
			BuildSource:   base.BuildSource,
			DerivedFrom:   base.ID,
			RequireLogin:  rule.RequireLogin,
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
	// Of the copy as it is by then: somebody may be saving its other settings now.
	updated, err := s.ChangeStack(ctx, existing.ID, func(cur Stack) (Stack, error) {
		cur.Strategy = base.Strategy
		cur.ComposePath = base.ComposePath
		cur.Env = rule.ApplyOverrides(base.Env)
		cur.DockerNetwork = rule.DockerNetwork
		cur.BuildSource, cur.BuildMachine = base.BuildSource, base.BuildMachine
		return cur, nil
	})
	if err != nil {
		return nil, fmt.Errorf("update branch deployment %s: %w", name, err)
	}
	return updated, nil
}

// deployBranchTarget builds from the ref when buildable, else redeploys the last healthy image.
func (s *Service) deployBranchTarget(ctx context.Context, target, base *Stack, p PushTrigger) error {
	req := DeployRequest{
		StackID:  target.ID,
		RuleName: pushRule(p.Owner, p.Repo, p.Branch),
	}
	// A compose stack always runs from its repository, also when only the stack names its file.
	if base.Strategy == StrategyCompose || base.BuildSource.Buildable() {
		req.Ref = p.SHA
		return s.deployUnlessConflict(ctx, target, req, p)
	}
	last, err := s.repo.LastHealthy(ctx, target.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve image to redeploy %s: %w", target.Name, err)
	}
	req.Image = last.Image
	return s.deployUnlessConflict(ctx, target, req, p)
}

var (
	// errDeployActive is a stack that takes no deploy until the one it has ends.
	errDeployActive = errors.New("already has an active deploy")
	// errNoReader is a stack whose secrets manager no connected runner reads, as while the server or a runner restarts.
	errNoReader = errors.New("no runner")
)

// deployUnlessConflict starts a push's deploy, or has it wait for the one under way or for a runner that reads the stack's
// secrets. A push is delivered again when something beside its deploy failed, and is not deployed a second time.
func (s *Service) deployUnlessConflict(ctx context.Context, target *Stack, req DeployRequest, p PushTrigger) error {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	done, err := s.deployedSince(ctx, req, p.at)
	if err != nil {
		return err
	}
	if done {
		return s.dropTakenBack(ctx, target, req.RuleName, p.Before)
	}
	_, err = s.Deploy(ctx, req)
	if errors.Is(err, errDeployActive) || errors.Is(err, errNoReader) {
		return s.waitForDeploy(ctx, target, req, p.Before)
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("deploy %s: %w", target.Name, err)
	}
	return nil
}

// deliveredWithin is how many of a stack's newest deploys are looked at for the newest of a push's branch.
const deliveredWithin = 20

// deployedSince is whether req is what its branch's newest deploy runs, started since at: an older one says nothing, as when a
// push in between was deployed too and this one takes it back.
func (s *Service) deployedSince(ctx context.Context, req DeployRequest, at time.Time) (bool, error) {
	if at.IsZero() {
		return false, nil
	}
	recent, err := s.repo.ListRecentByStackID(ctx, req.StackID, deliveredWithin)
	if err != nil {
		return false, fmt.Errorf("read the newest deploys of stack %s: %w", req.StackID, err)
	}
	i := slices.IndexFunc(recent, func(d *Deploy) bool { return d.RuleName == req.RuleName })
	if i < 0 {
		return false, nil
	}
	newest := recent[i]
	// Stored to the second.
	return newest.Ref == req.Ref && newest.Image == req.Image && !newest.CreatedAt.Before(at.Truncate(time.Second)), nil
}

// dropTakenBack forgets the waiting push of before, the commit a push moved its branch away from. Callers hold pushMu.
func (s *Service) dropTakenBack(ctx context.Context, target *Stack, ruleName, before string) error {
	return s.dropPushWhere(ctx, target, func(p *WaitingPush) bool { return p.RuleName == ruleName && p.Ref == before })
}

// waitForDeploy keeps req as target's newest push, unless the last deploy is of the same commit: a push is delivered again
// when something after its deploy failed, or it took a waiting commit back, which is then forgotten. Callers hold pushMu.
func (s *Service) waitForDeploy(ctx context.Context, target *Stack, req DeployRequest, before string) error {
	under, err := s.newestDeploy(ctx, target.ID)
	if err != nil {
		return err
	}
	if req.Ref == "" {
		return nil
	}
	if under.Ref == req.Ref {
		return s.dropTakenBack(ctx, target, req.RuleName, before)
	}
	return s.repo.KeepPush(ctx, WaitingPush{StackID: target.ID, Ref: req.Ref, RuleName: req.RuleName, DeployID: under.ID}, waitingPushChanged(target))
}

// newestDeploy is the last deploy of a stack that has had one.
func (s *Service) newestDeploy(ctx context.Context, stackID string) (*Deploy, error) {
	recent, err := s.repo.ListRecentByStackID(ctx, stackID, 1)
	if err != nil {
		return nil, fmt.Errorf("read the newest deploy of stack %s: %w", stackID, err)
	}
	if len(recent) == 0 {
		return &Deploy{}, nil
	}
	return recent[0], nil
}

// DeployWaitingPushes starts each push that waits for nothing any more: at boot, and as a runner connects, which may be the
// one that reads a stack's secrets.
func (s *Service) DeployWaitingPushes(ctx context.Context) error {
	stacks, err := s.repo.StacksWithWaitingPush(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range stacks {
		errs = append(errs, s.deployWaitingPush(ctx, id))
	}
	return errors.Join(errs...)
}

// deployWaitingPush starts the stack's waiting push once no deploy of it is under way, or drops it when no rule deploys its
// branch here any more, or when a later deploy than the one it waited for went well: someone deployed what they wanted to
// run, knowing of the push.
func (s *Service) deployWaitingPush(ctx context.Context, stackID string) error {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	push, err := s.repo.WaitingPush(ctx, stackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if push.WorkspaceArchived {
		return nil
	}
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return fmt.Errorf("get stack %s of a waiting push: %w", stackID, err)
	}
	last, err := s.newestDeploy(ctx, stackID)
	if err != nil {
		return err
	}
	wanted, err := s.stillWanted(ctx, stack, push)
	if err != nil {
		return err
	}
	if !wanted || last.ID != push.DeployID && last.Status == StatusHealthy {
		return s.repo.DropPush(ctx, stackID, waitingPushChanged(stack))
	}
	if push.Missed {
		return s.recordMissedPush(ctx, push)
	}
	_, err = s.Deploy(ctx, DeployRequest{StackID: stackID, Ref: push.Ref, RuleName: push.RuleName})
	// A deploy a person started meanwhile, or one a restart left alone, ends here too; a runner that connects comes here as well.
	if err == nil || errors.Is(err, errDeployActive) || errors.Is(err, errNoReader) {
		return nil
	}
	logging.FromCtx(ctx).Warn("a push that waited could not be deployed", "stack_id", stackID, "ref", push.Ref, "error", err)
	return s.repo.DropPush(ctx, stackID, waitingPushChanged(stack))
}

// recordMissedPush puts a push that waited while its workspace was archived in the stack's history as a deploy that failed
// before it began, for a person to retry. Its commit may have been taken back and its branch deleted since: nobody listened.
func (s *Service) recordMissedPush(ctx context.Context, push *WaitingPush) error {
	if busy, err := s.repo.HasActive(ctx, push.StackID); err != nil || busy {
		return err
	}
	stack, err := s.stacks.GetByID(ctx, push.StackID)
	if err != nil {
		return fmt.Errorf("record the missed push of stack %s: %w", push.StackID, err)
	}
	now := s.now().UTC()
	d := &Deploy{
		ID: ids.New(), StackID: stack.ID, ServiceID: stack.ID, Service: stack.Name, Target: stack.Machine, Ref: push.Ref, Kind: KindBuild,
		Status: StatusPending, Strategy: stack.Strategy, RuleName: push.RuleName, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, d, waitingPushChanged(stack), s.updatedEvent(d, d.Status)); err != nil {
		return fmt.Errorf("record the missed push of stack %s: %w", push.StackID, err)
	}
	line := LogLine{TS: now.UnixMilli(), Text: "deploy failed: this push was waiting when the workspace was archived, and was not deployed. " +
		"Pushes since then were not seen either. Retry deploys this commit; a new push deploys the branch as it is now"}
	if err := s.repo.AppendLogLines(ctx, d.ID, []LogLine{line}); err != nil {
		return fmt.Errorf("record the missed push of stack %s: %w", push.StackID, err)
	}
	if err := s.repo.SetOldServes(ctx, d.ID); err != nil {
		return fmt.Errorf("record the missed push of stack %s: %w", push.StackID, err)
	}
	return s.transition(ctx, d.ID, StatusFailed)
}

// deployPushBehind starts the push that waited for deployID to end, if one did.
func (s *Service) deployPushBehind(ctx context.Context, deployID string) error {
	d, err := s.repo.GetByID(ctx, deployID)
	if err != nil {
		return fmt.Errorf("start the push that waited for deploy %s: %w", deployID, err)
	}
	return s.deployWaitingPush(ctx, d.StackID)
}

// dropPushOf drops the stack's waiting push when it is of the branch, which is gone.
func (s *Service) dropPushOf(ctx context.Context, stack *Stack, rule string) error {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	return s.dropPushWhere(ctx, stack, func(p *WaitingPush) bool { return p.RuleName == rule })
}

// dropPushWhere drops the stack's waiting push when drop says so. Callers hold pushMu.
func (s *Service) dropPushWhere(ctx context.Context, stack *Stack, drop func(*WaitingPush) bool) error {
	push, err := s.repo.WaitingPush(ctx, stack.ID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && !drop(push)) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.repo.DropPush(ctx, stack.ID, waitingPushChanged(stack))
}

// pushRulePrefix starts the rule name of a deploy a push started.
const pushRulePrefix = "push:"

func pushRule(owner, repo, branch string) string {
	return fmt.Sprintf("%s%s/%s@%s", pushRulePrefix, owner, repo, branch)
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
	hostname := strings.ReplaceAll(rule.HostnameTemplate, "{branch}", rule.HostnameLabel(branch))
	main, port := serviceOnPort(containers, routes, rule.Port), rule.Port
	if main == nil {
		// Someone may have given the copy this hostname by hand, and knew which service it is for.
		own, err := s.ownRoute(ctx, target, hostname)
		if err != nil {
			return err
		}
		if own != nil {
			port = own.Port
			main = containers[slices.IndexFunc(containers, func(c *Container) bool { return c.ID == own.ContainerID })]
		}
	}
	if main == nil {
		return apperrs.Fatal(fmt.Errorf("%w: cannot tell which service of %s listens on port %d; give that service a hostname on %s first", apperrs.ErrInvalid, target.Name, rule.Port, base.Name))
	}
	want := []HostnameRoute{{Hostname: hostname, ContainerID: main.ID, Port: port}}
	var clash error
	if rule.ExposeAll && rule.DerivesClone() {
		var others []HostnameRoute
		others, clash = otherRoutes(containers, routes, main, port, hostname)
		want = append(want, others...)
	}
	if err := s.exposures.EnsureExposures(ctx, target, rule.DockerNetwork, want); err != nil {
		return fmt.Errorf("expose %s at %s: %w", target.Name, hostname, err)
	}
	return clash
}

// ownRoute is hostname's route to one of stack's services that runs, nil when it leads anywhere else.
func (s *Service) ownRoute(ctx context.Context, stack *Stack, hostname string) (*HostnameRoute, error) {
	if s.exposures == nil {
		return nil, nil
	}
	routes, err := s.exposures.HostnamesOf(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("hostnames of %s: %w", stack.Name, err)
	}
	containers, err := s.runnable(ctx, stack)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(routes, func(r HostnameRoute) bool {
		return strings.EqualFold(r.Hostname, hostname) && slices.ContainsFunc(containers, func(c *Container) bool { return c.ID == r.ContainerID })
	})
	if i < 0 {
		return nil, nil
	}
	return &routes[i], nil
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

// maxServiceSuffix leaves room for the branch in a label that also names a service and a port.
const maxServiceSuffix = 40

// otherRoutes is a hostname for each service and port routes holds beside main's, named after hostname and the service.
// Where two come down to one, the first keeps it, and the error names each such hostname once.
func otherRoutes(containers []*Container, routes []serviceRoute, main *Container, port int, hostname string) ([]HostnameRoute, error) {
	var out []HostnameRoute
	var clashes []string
	taken := map[string]bool{main.Name: true}
	for _, r := range routes {
		c := containerNamed(containers, r.service)
		if c == nil || (c.ID == main.ID && r.port == port) {
			continue
		}
		suffix := Slug(c.Name, maxServiceSuffix)
		if taken[c.Name] {
			suffix = strconv.Itoa(r.port)
			if c.ID != main.ID {
				suffix = Slug(c.Name, maxServiceSuffix) + "-" + suffix
			}
		}
		taken[c.Name] = true
		beside := besideHostname(hostname, suffix)
		if slices.ContainsFunc(out, func(o HostnameRoute) bool { return o.Hostname == beside }) {
			if !slices.Contains(clashes, beside) {
				clashes = append(clashes, beside)
			}
			continue
		}
		out = append(out, HostnameRoute{Hostname: beside, ContainerID: c.ID, Port: r.port})
	}
	if len(clashes) > 0 {
		return out, apperrs.Fatal(fmt.Errorf("%w: more than one service comes down to %s, which stays with the first; rename the others", apperrs.ErrConflict, strings.Join(clashes, ", ")))
	}
	return out, nil
}

// besideHostname puts suffix after hostname's first label, cut to fit one: x.example.com and api is x-api.example.com, which
// a certificate for *.example.com still covers.
func besideHostname(hostname, suffix string) string {
	label, rest, _ := strings.Cut(hostname, ".")
	if room := dnsLabelMaxLen - len(suffix) - 1; len(label) > room {
		label = strings.TrimRight(label[:room], "-")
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
		// One a deploy left out is not started; one somebody stopped by hand is.
		if !IsPlaceholder(base, c) && (c.Status != ServiceStatusStopped || !c.StoppedAt.IsZero()) {
			out[c.Name] = c.Declared
		}
	}
	return out, nil
}
