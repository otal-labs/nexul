package deploy

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// The bounds a sleeping copy lives in (ADR 0420).
const (
	// minSleepMinutes keeps a person who reads a page, or a run that thinks between two requests, from losing the copy.
	minSleepMinutes = 15
	maxSleepMinutes = 7 * 24 * 60
	// countsGap is how far apart two reports of a machine's requests may be before what came between them is unknown.
	countsGap = 90 * time.Second
	// wakeStale is when a stop or a start that never answered is over, and wakeRetry how soon one that failed may be asked for
	// again.
	wakeStale = 5 * time.Minute
	wakeRetry = 15 * time.Second
	// AsleepSuffix ends the router of a sleeping copy's hostname, and CheckSuffix the one an uptime check's own requests go
	// through while the copy may sleep, so neither counts as a visitor of the app.
	AsleepSuffix = "-asleep"
	CheckSuffix  = "-check"
)

// SleepState is where a branch copy stands between awake and asleep.
type SleepState struct {
	LastRequestAt time.Time
	AsleepAt      *time.Time
	WakingAt      *time.Time
	// Error is why it could not be woken when last asked.
	Error string
}

// CopyState is a branch copy and its sleep, nil when it never slept and none of its requests were followed.
type CopyState struct {
	StackID, BaseID, Branch string
	// RequireLogin is that its hostnames ask for a sign-in first.
	RequireLogin bool
	*SleepState
}

func (c CopyState) asleep() bool { return c.SleepState != nil && c.AsleepAt != nil }

// SleepRepo keeps when each branch copy was last asked for and whether it is asleep. Its writes answer whether they found
// the copy as they expected; their events go out only then.
type SleepRepo interface {
	// CopiesOn lists the branch copies on a machine.
	CopiesOn(ctx context.Context, machine string) ([]CopyState, error)
	// CopiesOfContainers is the branch copy each container belongs to; a container of any other stack is left out.
	CopiesOfContainers(ctx context.Context, containerIDs []string) (map[string]CopyState, error)
	// StrayRoutesToClose is the ids of the routes on machine that may lead to a copy that asks for a sign-in though their container's
	// own row does not say so: it is not known, or another stack's row holds the copy's container.
	StrayRoutesToClose(ctx context.Context, machine string, routes []GatewayRoute) ([]string, error)
	// ClosedCopyNamed is whether Docker's name for a container is that of a stack that asks for a sign-in, on any machine.
	ClosedCopyNamed(ctx context.Context, name string) (bool, error)
	// SleepOf is a stack's state, nil when it has none.
	SleepOf(ctx context.Context, stackID string) (*SleepState, error)
	AsleepAmong(ctx context.Context, stackIDs []string) (map[string]bool, error)
	NoteRequests(ctx context.Context, stackIDs []string, at time.Time) error
	// FallAsleep marks an awake copy asleep unless a request came after idleSince.
	FallAsleep(ctx context.Context, stackID string, idleSince, at time.Time, evts ...eventbus.OutboxEvent) (bool, error)
	// StartWaking claims a sleeping copy's start, unless one was asked for since stale, or failed since retry.
	StartWaking(ctx context.Context, stackID string, at, stale, retry time.Time) (bool, error)
	// WakeFailed keeps why a wake failed; false when the last one had failed too.
	WakeFailed(ctx context.Context, stackID, why string, evts ...eventbus.OutboxEvent) (bool, error)
	// Awake marks a sleeping copy awake as of at, and gives its heartbeats their full time again.
	Awake(ctx context.Context, stackID string, at time.Time, evts ...eventbus.OutboxEvent) (bool, error)
	// ForgetAwake drops what is known of a base stack's awake copies, so their idle time starts over.
	ForgetAwake(ctx context.Context, baseID string) error
}

// StackSleeper is the runner seam that stops and starts a stack's containers (ADR 0017).
type StackSleeper interface {
	// CanSleepOn reports whether a runner that can do both is connected on machine.
	CanSleepOn(machine string) bool
	SleepStack(ctx context.Context, machine, slug, strategy string) error
	// WakeStack returns once each upstream, a container:port, answers the gateway container.
	WakeStack(ctx context.Context, machine, slug, strategy, gateway string, upstreams []string) error
}

// StackSleep is a branch copy's sleep as its readers see it.
type StackSleep struct {
	AfterMinutes int        `json:"after_minutes" jsonschema:"Idle minutes until it sleeps, 0 when its rule never lets it."`
	Asleep       bool       `json:"asleep"`
	Waking       bool       `json:"waking,omitempty"`
	Since        *time.Time `json:"since,omitempty" jsonschema:"When it fell asleep."`
	Error        string     `json:"error,omitempty" jsonschema:"Why it could not be woken."`
	Unavailable  string     `json:"unavailable,omitempty" jsonschema:"Why it stays awake although its rule lets it sleep."`
}

// sleepWiring is what sleeping needs from outside, and what this process has heard of each machine's requests.
type sleepWiring struct {
	repo   SleepRepo
	runner StackSleeper
	// syncRoutes sends a machine's gateways their routes again, which follow who is asleep.
	syncRoutes func(ctx context.Context, machine string) error
	mu         sync.Mutex
	heard      map[string]heardCounts
	// work is the stops and starts a runner has not answered yet.
	work sync.WaitGroup
}

// heardCounts is an unbroken run of a machine's request reports, each of every proxy on it.
type heardCounts struct {
	from, last time.Time
	// partial is that the newest one left a proxy out.
	partial bool
}

// SetSleep wires sleeping copies; unset, none ever sleeps.
func (s *Service) SetSleep(repo SleepRepo, runner StackSleeper, syncRoutes func(ctx context.Context, machine string) error) {
	s.sleeps = &sleepWiring{repo: repo, runner: runner, syncRoutes: syncRoutes, heard: map[string]heardCounts{}}
}

// validateSleep holds a rule's idle time to its bounds, and to rules that make copies: a stack itself never sleeps.
func (r BranchDeployRule) validateSleep() error {
	if r.SleepAfterMinutes == 0 {
		return nil
	}
	if !r.DerivesClone() {
		return fmt.Errorf("%w: branch deploy rule %q deploys the stack itself, which never sleeps; only a rule that makes copies can have an idle time", apperrs.ErrInvalid, r.Pattern)
	}
	if r.SleepAfterMinutes < minSleepMinutes || r.SleepAfterMinutes > maxSleepMinutes {
		return fmt.Errorf("%w: the idle time of branch deploy rule %q must be between %d minutes and %d days", apperrs.ErrInvalid, r.Pattern, minSleepMinutes, maxSleepMinutes/(24*60))
	}
	return nil
}

// sleepAfter is the idle time base's rules give a copy of branch, 0 for never.
func sleepAfter(base *Stack, branch string) time.Duration {
	rule, ok := matchingRule(base.BranchDeployRules, branch)
	if !ok || !rule.DerivesClone() {
		return 0
	}
	return time.Duration(rule.SleepAfterMinutes) * time.Minute
}

// SleepOf is a copy's sleep for whoever reads the stack, nil for a stack that is no copy and for one that neither sleeps
// nor may.
func (s *Service) SleepOf(ctx context.Context, stack *Stack) (*StackSleep, error) {
	if s.sleeps == nil || stack.DerivedFrom == "" {
		return nil, nil
	}
	st, err := s.sleeps.repo.SleepOf(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	after, err := s.sleepAfterOf(ctx, stack.DerivedFrom, stack.Branch)
	if err != nil {
		return nil, err
	}
	out := &StackSleep{AfterMinutes: int(after / time.Minute)}
	if st != nil && st.AsleepAt != nil {
		out.Asleep, out.Since, out.Error, out.Waking = true, st.AsleepAt, st.Error, st.WakingAt != nil && st.Error == ""
		return out, nil
	}
	if after == 0 {
		return nil, nil
	}
	out.Unavailable, err = s.sleepBlocker(ctx, stack)
	return out, err
}

// sleepsOf is whether each of a base stack's copies is asleep, by id, for a list of them; a copy's own SleepOf says more.
func (s *Service) sleepsOf(ctx context.Context, baseID string, copies []*Stack) (map[string]*StackSleep, error) {
	out := map[string]*StackSleep{}
	if s.sleeps == nil || len(copies) == 0 {
		return out, nil
	}
	base, err := s.stacks.GetByID(ctx, baseID)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", baseID, err)
	}
	stackIDs := make([]string, len(copies))
	for i, c := range copies {
		stackIDs[i] = c.ID
	}
	asleep, err := s.asleepAmong(ctx, stackIDs)
	if err != nil {
		return nil, err
	}
	for _, c := range copies {
		if after := sleepAfter(base, c.Branch); after > 0 || asleep[c.ID] {
			out[c.ID] = &StackSleep{AfterMinutes: int(after / time.Minute), Asleep: asleep[c.ID]}
		}
	}
	return out, nil
}

func (s *Service) sleepAfterOf(ctx context.Context, baseID, branch string) (time.Duration, error) {
	base, err := s.stacks.GetByID(ctx, baseID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("get stack %s: %w", baseID, err)
	}
	return sleepAfter(base, branch), nil
}

// sleepBlocker is why a copy must stay awake: anything that could need it without a request Nexul sees and can answer.
func (s *Service) sleepBlocker(ctx context.Context, stack *Stack) (string, error) {
	routes, err := s.stackRoutes(ctx, stack.ID)
	if err != nil {
		return "", err
	}
	if len(routes) == 0 {
		return "It has no hostname, so no request could wake it.", nil
	}
	if slices.ContainsFunc(routes, func(r RequestRoute) bool { return r.Tunnel }) {
		return "It is reached through a tunnel gateway; only a proxy gateway can wake a copy.", nil
	}
	containers, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return "", fmt.Errorf("list services of stack %s: %w", stack.ID, err)
	}
	for _, c := range containers {
		if slices.ContainsFunc(c.Ports, func(p string) bool { return strings.Contains(p, ":") }) {
			return fmt.Sprintf("Its service %s publishes a port on the machine, where requests are not seen.", c.Name), nil
		}
	}
	if s.sleeps.leavesOut(stack.Machine) {
		return fmt.Sprintf("A Traefik on %s does not say what it was asked for, so an idle copy looks like a busy one.", stack.Machine), nil
	}
	if s.instanceURL == nil {
		return noInstanceURL, nil
	}
	if base, err := s.instanceURL(ctx); err != nil || base == "" {
		return noInstanceURL, nil //nolint:nilerr // an instance with no address yet answers an error here
	}
	if !s.sleeps.runner.CanSleepOn(stack.Machine) {
		return fmt.Sprintf("No runner on %s that can stop and start it is connected; an older one updates itself.", stack.Machine), nil
	}
	return "", nil
}

const noInstanceURL = "This instance has no address yet, so a sleeping copy's visitors could not be sent to the page that wakes it."

// followCopies takes a machine's request counts as its copies' visitors: one that was asked for is awake or woken, and one
// nobody asked for in its rule's idle time is put to sleep. Each report decides, so nothing polls.
func (s *Service) followCopies(ctx context.Context, p requestCountsEvent, routes []RequestRoute) error {
	if s.sleeps == nil {
		return nil
	}
	now := s.now().UTC()
	s.sleeps.hear(p.Machine, now, p.Partial)
	machine, counts := p.Machine, p.Counts
	copies, err := s.sleeps.repo.CopiesOn(ctx, machine)
	if err != nil || len(copies) == 0 {
		return err
	}
	asked, err := s.askedFor(ctx, copies, routes, counts)
	if err != nil {
		return err
	}
	bases, err := s.basesOf(ctx, copies)
	if err != nil {
		return err
	}
	var note []string
	var errs []error
	for _, c := range copies {
		if c.asleep() {
			// Behind a sign-in the count is anyone's; whoever is let in reaches the waiting page, which wakes it.
			if asked[c.StackID] && !c.RequireLogin {
				errs = append(errs, s.wake(ctx, c.StackID))
			}
			continue
		}
		after := bases.sleepAfter(c)
		if after == 0 {
			continue
		}
		if asked[c.StackID] || c.SleepState == nil {
			note = append(note, c.StackID)
			continue
		}
		if now.Sub(s.sleeps.idleSince(machine, c.LastRequestAt, now)) >= after {
			errs = append(errs, s.putToSleep(ctx, c.StackID, now.Add(-after)))
		}
	}
	if len(note) > 0 {
		errs = append(errs, s.sleeps.repo.NoteRequests(ctx, note, now))
	}
	return errors.Join(errs...)
}

// copyBases are the stacks some copies were made of, by id.
type copyBases map[string]*Stack

func (b copyBases) sleepAfter(c CopyState) time.Duration {
	base := b[c.BaseID]
	if base == nil {
		return 0
	}
	return sleepAfter(base, c.Branch)
}

func (s *Service) basesOf(ctx context.Context, copies []CopyState) (copyBases, error) {
	var stackIDs []string
	for _, c := range copies {
		if !slices.Contains(stackIDs, c.BaseID) {
			stackIDs = append(stackIDs, c.BaseID)
		}
	}
	stacks, err := s.stacks.ListByIDs(ctx, stackIDs)
	if err != nil {
		return nil, fmt.Errorf("list the stacks of %d copies: %w", len(copies), err)
	}
	out := make(copyBases, len(stacks))
	for _, st := range stacks {
		out[st.ID] = st
	}
	return out, nil
}

// hear notes a report of the machine's requests. A break in them, or one that leaves a proxy out, starts the run over: a
// request may have come that nobody counted.
func (w *sleepWiring) hear(machine string, now time.Time, partial bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	h := w.heard[machine]
	if partial || now.Sub(h.last) > countsGap {
		h.from = now
	}
	h.last, h.partial = now, partial
	w.heard[machine] = h
}

// idleSince is since when a copy whose last counted request came at last has surely had none: no earlier than the reports have
// been whole, and now when none came lately.
func (w *sleepWiring) idleSince(machine string, last, now time.Time) time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	h := w.heard[machine]
	if h.partial || now.Sub(h.last) > countsGap {
		return now
	}
	if h.from.After(last) {
		return h.from
	}
	return last
}

func (w *sleepWiring) leavesOut(machine string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.heard[machine].partial
}

// askedFor is which copies the counted routers served, a sleeping one's waiting page included and uptime checks not.
func (s *Service) askedFor(ctx context.Context, copies []CopyState, routes []RequestRoute, counts []routerCount) (map[string]bool, error) {
	asked := map[string]bool{}
	hit := map[string]bool{}
	for _, c := range counts {
		router, _, _ := strings.Cut(c.Router, "@")
		if c.Requests > 0 {
			hit[strings.TrimSuffix(router, AsleepSuffix)] = true
		}
	}
	if len(hit) == 0 {
		return asked, nil
	}
	stackIDs := make([]string, len(copies))
	for i, c := range copies {
		stackIDs[i] = c.StackID
	}
	containers, err := s.services.ListByStacks(ctx, stackIDs)
	if err != nil {
		return nil, fmt.Errorf("list containers of %d copies: %w", len(stackIDs), err)
	}
	stackOf := make(map[string]string, len(containers))
	for _, c := range containers {
		stackOf[c.ID] = c.StackID
	}
	for _, r := range routes {
		if id := stackOf[r.ContainerID]; id != "" && hit[r.Router] {
			asked[id] = true
		}
	}
	return asked, nil
}

// putToSleep stops an idle copy, unless something stands in the way, a deploy or a cron job's run is at work on it, or a
// request came since idleSince. Its hostnames go to the waiting page before its containers stop.
func (s *Service) putToSleep(ctx context.Context, stackID string, idleSince time.Time) error {
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if why, err := s.sleepBlocker(ctx, stack); err != nil || why != "" {
		return err
	}
	if busy, err := s.repo.HasActive(ctx, stackID); err != nil || busy {
		return err
	}
	if s.jobs != nil {
		if runs, err := s.jobs.RunningOf(ctx, stackID); err != nil || len(runs) > 0 {
			return err
		}
	}
	evt, err := s.sleepEvent(ctx, stack, TopicStackSlept, "")
	if err != nil {
		return err
	}
	slept, err := s.sleeps.repo.FallAsleep(ctx, stackID, idleSince, s.now().UTC(), evt)
	if err != nil || !slept {
		return err
	}
	s.inBackground(ctx, "put a copy to sleep", func(ctx context.Context) error {
		if err := s.sleeps.syncRoutes(ctx, stack.Machine); err != nil {
			return errors.Join(err, s.markAwake(ctx, stack))
		}
		// The gateways took their time, and a stop now would land on what a visitor or a deploy has started since.
		if still, err := s.stillAsleep(ctx, stackID); err != nil || !still {
			return err
		}
		// A stop that failed, or whose answer was lost, may have stopped some or all of it. Asleep is the state its next request
		// repairs, and settleSleep finds a copy that never stopped.
		return s.sleeps.runner.SleepStack(ctx, stack.Machine, stack.Slug, string(stack.Strategy))
	})
	return nil
}

// stillAsleep is whether nothing has asked for a sleeping copy since: neither a wake nor a deploy.
func (s *Service) stillAsleep(ctx context.Context, stackID string) (bool, error) {
	st, err := s.sleeps.repo.SleepOf(ctx, stackID)
	if err != nil || st == nil || st.AsleepAt == nil || st.WakingAt != nil {
		return false, err
	}
	busy, err := s.repo.HasActive(ctx, stackID)
	return !busy, err
}

// WakeStack starts a sleeping copy for a person or an agent that may change it; one that is awake stays as it is.
func (s *Service) WakeStack(ctx context.Context, stackID string) (*StackSleep, error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("wake stack %s: %w", stackID, err)
	}
	if err := s.wake(ctx, stack.ID); err != nil {
		return nil, err
	}
	st, err := s.SleepOf(ctx, stack)
	if err != nil {
		return nil, err
	}
	if st == nil {
		st = &StackSleep{}
	}
	return st, nil
}

// wakeFor wakes the copy a hostname's container belongs to and answers its state, nil when it never slept. It is a
// stranger's request, so it takes no right and gives nothing but the state away.
func (s *Service) wakeFor(ctx context.Context, containerID, proof string) (*SleepState, error) {
	if s.sleeps == nil {
		return nil, apperrs.ErrNotFound
	}
	c, err := s.services.Get(ctx, containerID)
	if err != nil {
		return nil, err
	}
	stack, err := s.stacks.GetByID(ctx, c.StackID)
	if err != nil {
		return nil, err
	}
	// Its gateway asked for the sign-in; anyone else who knows the address did not pass it.
	if stack.RequireLogin && !hmac.Equal([]byte(proof), []byte(s.GatewayProof(containerID))) {
		return nil, apperrs.ErrNotFound
	}
	if err := s.wake(ctx, c.StackID); err != nil {
		return nil, err
	}
	return s.sleeps.repo.SleepOf(ctx, c.StackID)
}

// wake has a sleeping copy's containers started, once for however many ask. A deploy at work on it leaves it awake by
// itself.
func (s *Service) wake(ctx context.Context, stackID string) error {
	if s.sleeps == nil {
		return nil
	}
	st, err := s.sleeps.repo.SleepOf(ctx, stackID)
	if err != nil || st == nil || st.AsleepAt == nil {
		return err
	}
	if busy, err := s.repo.HasActive(ctx, stackID); err != nil || busy {
		return err
	}
	now := s.now().UTC()
	claimed, err := s.sleeps.repo.StartWaking(ctx, stackID, now, now.Add(-wakeStale), now.Add(-wakeRetry))
	if err != nil || !claimed {
		return err
	}
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", stackID, err)
	}
	upstreams, err := s.upstreamsOf(ctx, stackID)
	if err != nil {
		return err
	}
	gateway, _ := s.resolveGatewayJoin(ctx, stack)
	s.inBackground(ctx, "wake a copy", func(ctx context.Context) error {
		err := s.sleeps.runner.WakeStack(ctx, stack.Machine, stack.Slug, string(stack.Strategy), gateway, upstreams)
		if err == nil {
			return s.markAwake(ctx, stack)
		}
		why := strings.TrimPrefix(err.Error(), apperrs.ErrConflict.Error()+": ")
		evt, evtErr := s.sleepEvent(ctx, stack, TopicStackWakeFailed, why)
		if evtErr != nil {
			return errors.Join(err, evtErr)
		}
		_, storeErr := s.sleeps.repo.WakeFailed(ctx, stackID, why, evt)
		return errors.Join(err, storeErr)
	})
	return nil
}

// markAwake sends a copy's hostnames back to its containers.
func (s *Service) markAwake(ctx context.Context, stack *Stack) error {
	evt, err := s.sleepEvent(ctx, stack, TopicStackWoke, "")
	if err != nil {
		return err
	}
	woke, err := s.sleeps.repo.Awake(ctx, stack.ID, s.now().UTC(), evt)
	if err != nil || !woke {
		return err
	}
	return s.sleeps.syncRoutes(ctx, stack.Machine)
}

// awakeAfterDeploy marks a sleeping copy awake once a deploy has started it. Best-effort, as the healthy deploy has
// landed: a copy left marked asleep is woken by its next request.
func (s *Service) awakeAfterDeploy(ctx context.Context, deployID string) {
	if s.sleeps == nil {
		return
	}
	err := func() error {
		d, err := s.repo.GetByID(ctx, deployID)
		if err != nil {
			return err
		}
		st, err := s.sleeps.repo.SleepOf(ctx, d.StackID)
		if err != nil || st == nil {
			return err
		}
		if st.AsleepAt == nil {
			return s.sleeps.repo.NoteRequests(ctx, []string{d.StackID}, s.now().UTC())
		}
		stack, err := s.stacks.GetByID(ctx, d.StackID)
		if err != nil {
			return err
		}
		return s.markAwake(ctx, stack)
	}()
	if err != nil {
		logging.FromCtx(ctx).Warn("a deployed copy could not be marked awake", "deploy_id", deployID, "error", err)
	}
}

// sleepRulesChanged starts the idle time of a base stack's copies over when one of its rules' idle times changed, and has
// the gateways tell their uptime checks from visitors.
func (s *Service) sleepRulesChanged(ctx context.Context, before, after *Stack) {
	if s.sleeps == nil || after.DerivedFrom != "" || slices.EqualFunc(before.BranchDeployRules, after.BranchDeployRules, func(a, b BranchDeployRule) bool {
		return a.Pattern == b.Pattern && a.SleepAfterMinutes == b.SleepAfterMinutes
	}) {
		return
	}
	if err := errors.Join(s.sleeps.repo.ForgetAwake(ctx, after.ID), s.sleeps.syncRoutes(ctx, after.Machine)); err != nil {
		logging.FromCtx(ctx).Warn("a stack's copies did not start their idle time over", "stack_id", after.ID, "error", err)
	}
}

// resting reports whether a copy is asleep, or past its idle time and about to be: its cron jobs then skip their times, so
// that none keeps it awake.
func (s *Service) resting(ctx context.Context, stack *Stack) (bool, error) {
	if s.sleeps == nil || stack.DerivedFrom == "" {
		return false, nil
	}
	st, err := s.sleeps.repo.SleepOf(ctx, stack.ID)
	if err != nil || st == nil {
		return false, err
	}
	if st.AsleepAt != nil {
		return true, nil
	}
	after, err := s.sleepAfterOf(ctx, stack.DerivedFrom, stack.Branch)
	now := s.now()
	if err != nil || after == 0 || now.Sub(s.sleeps.idleSince(stack.Machine, st.LastRequestAt, now)) < after {
		return false, err
	}
	why, err := s.sleepBlocker(ctx, stack)
	return why == "", err
}

// asleepAmong is which of the stacks are asleep.
func (s *Service) asleepAmong(ctx context.Context, stackIDs []string) (map[string]bool, error) {
	if s.sleeps == nil || len(stackIDs) == 0 {
		return nil, nil
	}
	return s.sleeps.repo.AsleepAmong(ctx, stackIDs)
}

// stoppedOnPurpose is whether a container that went down at at was stopped by its copy's sleep, so that how it ended is
// nobody's crash. One that dies once it was asked to start again crashed.
func (s *Service) stoppedOnPurpose(ctx context.Context, stackID string, at time.Time) (bool, error) {
	if s.sleeps == nil {
		return false, nil
	}
	st, err := s.sleeps.repo.SleepOf(ctx, stackID)
	if err != nil || st == nil || st.AsleepAt == nil {
		return false, err
	}
	return st.WakingAt == nil || at.Before(*st.WakingAt), nil
}

func (s *Service) settleSleeps(ctx context.Context, copies map[string]*Stack, running map[string]bool) error {
	if s.sleeps == nil {
		return nil
	}
	var errs []error
	for _, stack := range copies {
		errs = append(errs, s.settleSleep(ctx, stack, running))
	}
	return errors.Join(errs...)
}

// settleSleep marks a copy awake that a runner sees running although it was put to sleep: its stop never happened. It looks
// only once no stop can still be at work, and takes every service a hostname leads to.
func (s *Service) settleSleep(ctx context.Context, stack *Stack, running map[string]bool) error {
	st, err := s.sleeps.repo.SleepOf(ctx, stack.ID)
	if err != nil || st == nil || st.AsleepAt == nil || st.WakingAt != nil || s.now().Sub(*st.AsleepAt) <= wakeStale {
		return err
	}
	routes, err := s.stackRoutes(ctx, stack.ID)
	if err != nil {
		return err
	}
	containers, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return fmt.Errorf("list services of stack %s: %w", stack.ID, err)
	}
	for _, c := range containers {
		routed := slices.ContainsFunc(routes, func(r RequestRoute) bool { return r.ContainerID == c.ID })
		if routed && !running[c.ContainerName] {
			return nil
		}
	}
	return s.markAwake(ctx, stack)
}

// RouteState is how a hostname of a container is routed now: whether its stack may sleep, whether it does, and whether it asks
// for a sign-in first.
type RouteState struct{ May, Asleep, Login bool }

// GatewayRoute is one hostname's way to a container, by the id it was made with and by Docker's name.
type GatewayRoute struct {
	ID        string `json:"id"`
	Container string `json:"container"`
	Name      string `json:"name"`
}

// StrayRoutesToClose is the ids of the routes on machine that may lead to a closed copy through a row that is not the copy's own.
func (s *Service) StrayRoutesToClose(ctx context.Context, machine string, routes []GatewayRoute) ([]string, error) {
	if s.sleeps == nil {
		return nil, nil
	}
	return s.sleeps.repo.StrayRoutesToClose(ctx, machine, routes)
}

// IsClosedCopy is whether name, one Docker knows a container by, belongs to a stack that asks for a sign-in.
func (s *Service) IsClosedCopy(ctx context.Context, name string) (bool, error) {
	if s.sleeps == nil || name == "" {
		return false, nil
	}
	return s.sleeps.repo.ClosedCopyNamed(ctx, name)
}

// RouteStates answers for each container of a branch copy that sleeps, may, or asks for a sign-in; the rest are left out.
func (s *Service) RouteStates(ctx context.Context, containerIDs []string) (map[string]RouteState, error) {
	out := map[string]RouteState{}
	if s.sleeps == nil {
		return out, nil
	}
	copies, err := s.sleeps.repo.CopiesOfContainers(ctx, containerIDs)
	if err != nil || len(copies) == 0 {
		return out, err
	}
	bases, err := s.basesOf(ctx, slices.Collect(maps.Values(copies)))
	if err != nil {
		return nil, err
	}
	for id, c := range copies {
		if r := (RouteState{May: bases.sleepAfter(c) > 0, Asleep: c.asleep(), Login: c.RequireLogin}); r != (RouteState{}) {
			out[id] = r
		}
	}
	return out, nil
}

// upstreamsOf lists a stack's routed services as the gateway dials them, container:port.
func (s *Service) upstreamsOf(ctx context.Context, stackID string) ([]string, error) {
	routes, err := s.stackRoutes(ctx, stackID)
	if err != nil {
		return nil, err
	}
	containers, err := s.services.ListByStack(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list services of stack %s: %w", stackID, err)
	}
	var out []string
	for _, r := range routes {
		i := slices.IndexFunc(containers, func(c *Container) bool { return c.ID == r.ContainerID })
		if i < 0 || containers[i].ContainerName == "" || r.Port == 0 {
			continue
		}
		if up := net.JoinHostPort(containers[i].ContainerName, strconv.Itoa(r.Port)); !slices.Contains(out, up) {
			out = append(out, up)
		}
	}
	return out, nil
}

func (s *Service) sleepEvent(ctx context.Context, stack *Stack, topic, why string) (eventbus.OutboxEvent, error) {
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return eventbus.OutboxEvent{}, err
	}
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: StackSleepEvent{
		WorkspaceID: place.WorkspaceID, ProjectID: place.ProjectID, StackID: stack.ID, StackName: stack.Name, BaseStackID: stack.DerivedFrom, Branch: stack.Branch, Error: why,
	}}, nil
}

// inBackground runs what waits for a runner's answer, which outlives the request or report that asked for it.
func (s *Service) inBackground(ctx context.Context, what string, fn func(context.Context) error) {
	log := logging.FromCtx(ctx)
	ctx = context.WithoutCancel(ctx)
	s.sleeps.work.Add(1)
	logging.Go(log, what, func() {
		defer s.sleeps.work.Done()
		if err := fn(ctx); err != nil {
			log.Warn(what, "error", err)
		}
	})
}
