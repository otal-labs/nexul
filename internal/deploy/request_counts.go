package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// TopicRunnerRequestCounts is the internal bus topic a machine runner's proxy counts arrive on; never part of the catalog.
const TopicRunnerRequestCounts = "runner.request_counts"

const (
	// requestRetention is how long a stack's minutes are kept.
	requestRetention = 24 * time.Hour
	// requestWindowMinutes is how many minutes a stack's request counts show.
	requestWindowMinutes = 60
	// requestLag keeps the tunnel poll behind now, because Cloudflare's dataset arrives a little late.
	requestLag = 2 * time.Minute
	// requestCatchUp bounds how many minutes one poll reads or marks after a stall; older ones stay missing.
	requestCatchUp = 5
	requestEvery   = time.Minute
)

// RequestRoute is one exposure as request counting sees it, mirrored from dns (ADR 0017): the Traefik router its
// labels name, the hostname and the container it reaches, and who counts it.
type RequestRoute struct {
	Router      string
	Hostname    string
	ContainerID string
	Port        int
	ZoneID      string
	Machine     string
	// Tunnel is true when Cloudflare counts the hostname and false when the machine's Traefik does.
	Tunnel bool
}

// HostMinute is one hostname's requests in one minute, and how many answered 5xx.
type HostMinute struct {
	Hostname string
	Minute   time.Time
	Requests int64
	Errors   int64
}

// RequestSources is the dns seam request counting reads (ADR 0017): where hostnames are routed, and Cloudflare's
// per-minute counts for the tunnel ones.
type RequestSources interface {
	Routes(ctx context.Context) ([]RequestRoute, error)
	TunnelCounts(ctx context.Context, zoneID string, hostnames []string, from, to time.Time) ([]HostMinute, error)
}

// RequestAdd is requests and 5xx answers for a stack's minute: a delta for Add, the whole minute for Set.
type RequestAdd struct {
	StackID  string
	Minute   time.Time
	Requests int64
	Errors   int64
}

// RequestMinute is one stored minute; nil counts mean nothing could count it, which is not zero.
type RequestMinute struct {
	Minute   time.Time
	Requests *int64
	Errors   *int64
}

// RequestSource is who counted a minute: each source keeps its own count, and a minute reads as their sum.
type RequestSource string

const (
	// SourceProxy is the machine's Traefik, whose counts Add sums in.
	SourceProxy RequestSource = "proxy"
	// SourceTunnel is Cloudflare, whose counts Set replaces.
	SourceTunnel RequestSource = "tunnel"
)

// RequestRepo is the persistence contract for a stack's per-minute request counts.
type RequestRepo interface {
	// Add sums each entry into the proxy's count of its minute, which replaces a missing one.
	Add(ctx context.Context, adds []RequestAdd) error
	// Set replaces the tunnel's count of each entry's minute, so reading the same minute again changes nothing.
	Set(ctx context.Context, sets []RequestAdd) error
	// MarkMissing stores the source's count of the minute as missing for each stack that has none yet.
	MarkMissing(ctx context.Context, source RequestSource, stackIDs []string, minute time.Time) error
	// Since returns a stack's stored minutes from the given one on, oldest first, each the sum of its sources; a
	// minute is missing only when every source's count of it is.
	Since(ctx context.Context, stackID string, from time.Time) ([]RequestMinute, error)
	// Prune drops every stack's minutes before the given time.
	Prune(ctx context.Context, before time.Time) error
}

// RequestWindow is a stack's last hour, one slot per minute from From; null is a minute nobody could count.
type RequestWindow struct {
	Counted   bool      `json:"counted"`
	From      time.Time `json:"from"`
	Requests  []*int64  `json:"requests"`
	Errors5xx []*int64  `json:"errors_5xx"`
	// ErrorRateUnavailable is why the stack's error-rate rule cannot watch it; empty when it can.
	ErrorRateUnavailable string `json:"error_rate_unavailable"`
}

// requestState is the counting wiring and the poll's place in time.
type requestState struct {
	sources RequestSources
	repo    RequestRepo
	// polled is the end of the last window read; the next one starts there, or requestCatchUp back on a fresh process.
	polled time.Time
	// probes remembers, per zone, whether Cloudflare refused the token its analytics; probeMu guards it, since stack
	// reads and the poll run on different goroutines. One caller asks about a zone at a time.
	probing turns.Turns
	probeMu sync.Mutex
	probes  map[string]analyticsProbe
	// unreadable is the zones the last poll could not read, so a zone that stays so warns once, not every minute;
	// only the poll touches it.
	unreadable map[string]bool
}

type analyticsProbe struct {
	at     time.Time
	denied bool
}

// routerCount and requestCountsEvent mirror the runner's event independently (ADR 0017).
type routerCount struct {
	Router   string `json:"router"`
	Requests int64  `json:"requests"`
	Errors   int64  `json:"errors"`
}

type requestCountsEvent struct {
	Machine string        `json:"machine"`
	Counts  []routerCount `json:"counts"`
	// Partial is that a proxy on the machine did not answer, so Counts leaves out what it served.
	Partial bool `json:"partial"`
}

// SetRequestCounts wires request counting; unset, no stack has counts.
func (s *Service) SetRequestCounts(sources RequestSources, repo RequestRepo) {
	s.requests = &requestState{sources: sources, repo: repo}
}

// wantsCounts says whether a stack's requests are worth counting: only a stack whose error-rate rule is on, so
// Cloudflare is asked about nothing else.
func wantsCounts(stack *Stack) bool { return stack.ErrorRate.Enabled }

// HandleRequestCounts is the runner.request_counts consumer: it adds what a machine's proxy routers served to the
// minute it arrived in. Every stack the machine's proxy gateways carry gets its minute, even at zero requests, since
// a frame that arrived says the counters were read.
func (s *Service) HandleRequestCounts(ctx context.Context, ev eventbus.Event) error {
	var p requestCountsEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicRunnerRequestCounts, err))
	}
	if s.requests == nil {
		return nil
	}
	routes, err := s.requests.sources.Routes(ctx)
	if err != nil {
		return fmt.Errorf("list routes: %w", err)
	}
	// Logged, not returned: the bus would give the whole report again, and its counts add up. The next one looks again.
	if err := s.followCopies(ctx, p, routes); err != nil {
		logging.FromCtx(ctx).Warn("follow the branch copies", "machine", p.Machine, "error", err)
	}
	routerStack := map[string]string{}
	minute := s.now().UTC().Truncate(time.Minute)
	adds := map[string]*RequestAdd{}
	for _, r := range routes {
		if r.Tunnel || r.Machine != p.Machine {
			continue
		}
		stackID, err := s.countedStack(ctx, r.ContainerID)
		if err != nil {
			return err
		}
		if stackID == "" {
			continue
		}
		routerStack[r.Router] = stackID
		adds[stackID] = &RequestAdd{StackID: stackID, Minute: minute}
	}
	for _, c := range p.Counts {
		router, _, _ := strings.Cut(c.Router, "@")
		if add := adds[routerStack[router]]; add != nil {
			add.Requests += c.Requests
			add.Errors += c.Errors
		}
	}
	return s.requests.repo.Add(ctx, addList(adds))
}

// countedStack is the stack a container belongs to when its requests are counted, "" otherwise.
func (s *Service) countedStack(ctx context.Context, containerID string) (string, error) {
	c, err := s.services.Get(ctx, containerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get container %s: %w", containerID, err)
	}
	stack, err := s.stacks.GetByID(ctx, c.StackID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get stack %s: %w", c.StackID, err)
	}
	if !wantsCounts(stack) {
		return "", nil
	}
	return stack.ID, nil
}

// RunRequestCounts polls Cloudflare for the tunnel hostnames' counts every minute, marks the minutes nobody counted
// as missing, drops what is older than a day, and then checks every error-rate rule against what is stored. Only a
// stack with an error-rate rule is counted, so with none it reads nothing until a commit to stacks switches one on.
func (s *Service) RunRequestCounts(ctx context.Context, commits func() <-chan struct{}, log *slog.Logger) {
	if s.requests == nil {
		return
	}
	ticker := time.NewTicker(requestEvery)
	defer ticker.Stop()
	var looked <-chan struct{}
	for counting := true; ; {
		if counting {
			// Taken before the rules are read, so a rule switched on after that read is not waited past.
			looked = commits()
			if err := s.pollRequestCounts(ctx, log); err != nil && ctx.Err() == nil {
				log.Warn("request counts poll failed", "error", err)
			}
			counting = s.evaluateErrorRates(ctx, log)
		}
		if !counting {
			var live bool
			if counting, live = s.awaitErrorRateRule(ctx, looked, commits, log); !live {
				return
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// awaitErrorRateRule sleeps until a commit switches an error-rate rule on, reading only the rules at each commit, and
// drops the minutes already stored once they pass requestRetention. committed closes at the first commit since the rules
// were last read. live is false once ctx ends.
func (s *Service) awaitErrorRateRule(ctx context.Context, committed <-chan struct{}, commits func() <-chan struct{}, log *slog.Logger) (counting, live bool) {
	expire := time.NewTimer(requestRetention)
	defer expire.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, false
		case <-expire.C:
			if err := s.requests.repo.Prune(ctx, s.now().UTC().Add(-requestRetention)); err != nil && ctx.Err() == nil {
				log.Warn("prune request counts", "error", err)
			}
		case <-committed:
			committed = commits()
			stacks, err := s.stacks.ListWithErrorRate(ctx)
			if err != nil || len(stacks) > 0 {
				return true, true
			}
		}
	}
}

// pollRequestCounts reads the minutes that have settled since the last poll: tunnel hostnames from Cloudflare, one
// query per zone. A zone that fails leaves its minutes unwritten, and so missing, rather than retrying into a later
// minute. Then every counted stack's still-empty minute is marked missing.
func (s *Service) pollRequestCounts(ctx context.Context, log *slog.Logger) error {
	end := s.now().UTC().Add(-requestLag).Truncate(time.Minute)
	from := s.requests.polled
	if from.Before(end.Add(-requestCatchUp * time.Minute)) {
		from = end.Add(-requestCatchUp * time.Minute)
	}
	defer func() { s.requests.polled = end }()
	if err := s.requests.repo.Prune(ctx, end.Add(-requestRetention)); err != nil {
		return fmt.Errorf("prune request counts: %w", err)
	}
	if !from.Before(end) {
		return nil
	}
	routes, err := s.requests.sources.Routes(ctx)
	if err != nil {
		return fmt.Errorf("list routes: %w", err)
	}
	counted := map[RequestSource]map[string]bool{SourceProxy: {}, SourceTunnel: {}}
	byZone := map[string][]RequestRoute{}
	stackOf := map[string]string{}
	for _, r := range routes {
		stackID, err := s.countedStack(ctx, r.ContainerID)
		if err != nil {
			return err
		}
		if stackID == "" {
			continue
		}
		stackOf[r.ContainerID] = stackID
		if r.Tunnel {
			counted[SourceTunnel][stackID] = true
			byZone[r.ZoneID] = append(byZone[r.ZoneID], r)
			continue
		}
		counted[SourceProxy][stackID] = true
	}
	sums := s.zoneSums(ctx, log, byZone, stackOf, from, end)
	if err := s.requests.repo.Set(ctx, addList(sums)); err != nil {
		return fmt.Errorf("set request counts: %w", err)
	}
	for source, stackIDs := range counted {
		for m := from; m.Before(end); m = m.Add(time.Minute) {
			if err := s.requests.repo.MarkMissing(ctx, source, slices.Sorted(maps.Keys(stackIDs)), m); err != nil {
				return fmt.Errorf("mark missing %s request minutes: %w", source, err)
			}
		}
	}
	return nil
}

// zoneSums reads every zone and adds up a stack's hostnames across them. A stack with a zone that failed gets no sum
// at all, since half a total would replace a good count with a low one.
func (s *Service) zoneSums(ctx context.Context, log *slog.Logger, byZone map[string][]RequestRoute, stackOf map[string]string, from, end time.Time) map[stackMinute]*RequestAdd {
	sums := map[stackMinute]*RequestAdd{}
	unread := map[string]bool{}
	for zone, zoneRoutes := range byZone {
		zoneSums, err := s.tunnelSums(ctx, zone, zoneRoutes, stackOf, from, end)
		if err != nil {
			if !s.requests.unreadable[zone] {
				log.Warn("request counts unavailable for a zone", "zone", zone, "error", err)
			}
			if s.requests.unreadable == nil {
				s.requests.unreadable = map[string]bool{}
			}
			s.requests.unreadable[zone] = true
			for _, r := range zoneRoutes {
				unread[stackOf[r.ContainerID]] = true
			}
			continue
		}
		if s.requests.unreadable[zone] {
			log.Info("request counts readable again for a zone", "zone", zone)
			delete(s.requests.unreadable, zone)
		}
		for k, a := range zoneSums {
			if sum := sums[k]; sum != nil {
				sum.Requests += a.Requests
				sum.Errors += a.Errors
				continue
			}
			sums[k] = a
		}
	}
	for k := range sums {
		if unread[k.stack] {
			delete(sums, k)
		}
	}
	return sums
}

type stackMinute struct {
	stack  string
	minute time.Time
}

// tunnelSums reads a zone's hostnames over [from, end) and returns a total for each stack and minute, at zero where
// Cloudflare reported nothing: a successful read with no traffic is zero requests, not a gap.
func (s *Service) tunnelSums(ctx context.Context, zone string, routes []RequestRoute, stackOf map[string]string, from, end time.Time) (map[stackMinute]*RequestAdd, error) {
	stackByHost := map[string]string{}
	for _, r := range routes {
		stackByHost[strings.ToLower(r.Hostname)] = stackOf[r.ContainerID]
	}
	counts, err := s.requests.sources.TunnelCounts(ctx, zone, slices.Sorted(maps.Keys(stackByHost)), from, end)
	if err != nil {
		return nil, err
	}
	sums := map[stackMinute]*RequestAdd{}
	for _, stackID := range stackByHost {
		for m := from; m.Before(end); m = m.Add(time.Minute) {
			sums[stackMinute{stackID, m}] = &RequestAdd{StackID: stackID, Minute: m}
		}
	}
	for _, c := range counts {
		if add := sums[stackMinute{stackByHost[strings.ToLower(c.Hostname)], c.Minute.UTC()}]; add != nil {
			add.Requests += c.Requests
			add.Errors += c.Errors
		}
	}
	return sums, nil
}

// RequestWindow returns a stack's last hour of counts. The caller has already read the stack. Counted is false for a
// stack with no hostname, which has nothing to count.
func (s *Service) RequestWindow(ctx context.Context, stack *Stack) (*RequestWindow, error) {
	w := &RequestWindow{Requests: []*int64{}, Errors5xx: []*int64{}}
	if s.requests == nil {
		return w, nil
	}
	routes, err := s.stackRoutes(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	w.ErrorRateUnavailable = s.errorRateUnavailable(ctx, routes)
	if len(routes) == 0 {
		return w, nil
	}
	w.Counted = true
	w.From = s.now().UTC().Truncate(time.Minute).Add(-(requestWindowMinutes - 1) * time.Minute)
	w.Requests = make([]*int64, requestWindowMinutes)
	w.Errors5xx = make([]*int64, requestWindowMinutes)
	rows, err := s.requests.repo.Since(ctx, stack.ID, w.From)
	if err != nil {
		return nil, fmt.Errorf("read request counts of stack %s: %w", stack.ID, err)
	}
	for _, row := range rows {
		if i := int(row.Minute.Sub(w.From) / time.Minute); i >= 0 && i < requestWindowMinutes {
			w.Requests[i], w.Errors5xx[i] = row.Requests, row.Errors
		}
	}
	return w, nil
}

// stackRoutes lists the exposures that reach one of the stack's containers.
func (s *Service) stackRoutes(ctx context.Context, stackID string) ([]RequestRoute, error) {
	if s.requests == nil {
		return nil, nil
	}
	routes, err := s.requests.sources.Routes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	containers, err := s.services.ListByStack(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("list containers of stack %s: %w", stackID, err)
	}
	ids := map[string]bool{}
	for _, c := range containers {
		ids[c.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(routes), func(r RequestRoute) bool { return !ids[r.ContainerID] }), nil
}

// addList flattens adds in a stable order.
func addList[K comparable](adds map[K]*RequestAdd) []RequestAdd {
	list := make([]RequestAdd, 0, len(adds))
	for _, a := range adds {
		list = append(list, *a)
	}
	slices.SortFunc(list, func(a, b RequestAdd) int {
		if c := strings.Compare(a.StackID, b.StackID); c != 0 {
			return c
		}
		return a.Minute.Compare(b.Minute)
	})
	return list
}
